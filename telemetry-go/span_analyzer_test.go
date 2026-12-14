package telemetry

import (
	"context"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

// --- ExtractServiceInfo ---

func TestExtractServiceInfo_Basic(t *testing.T) {
	res := testResource("my-service", "production", "prod")
	tp, cap := newTestTP(res)
	s := makeSpan(tp, cap, "op", trace.SpanKindInternal)

	info := ExtractServiceInfo(s)
	if info == nil {
		t.Fatal("expected non-nil ServiceInfo")
	}
	if info.Name != "my-service" {
		t.Errorf("Name: got %q, want %q", info.Name, "my-service")
	}
	if info.Namespace != "production" {
		t.Errorf("Namespace: got %q, want %q", info.Namespace, "production")
	}
	if info.Environment != "prod" {
		t.Errorf("Environment: got %q, want %q", info.Environment, "prod")
	}
	if len(info.Hash) != 64 {
		t.Errorf("Hash length: got %d, want 64", len(info.Hash))
	}
}

func TestExtractServiceInfo_CurrentSemconvEnvironment(t *testing.T) {
	serviceInfo := func(res *resource.Resource) *ServiceInfo {
		tp, cap := newTestTP(res)
		return ExtractServiceInfo(makeSpan(tp, cap, "op", trace.SpanKindInternal))
	}
	older := serviceInfo(testResource("my-service", "production", "prod"))

	res := resource.NewSchemaless(
		attribute.String("service.name", "my-service"),
		attribute.String("service.namespace", "production"),
		attribute.String("deployment.environment.name", "prod"),
		attribute.String("deployment.environment", "staging"),
	)
	current := serviceInfo(res)
	if current == nil || older == nil {
		t.Fatal("expected non-nil ServiceInfo")
	}
	if current.Environment != "prod" {
		t.Errorf("Environment: got %q, want prod", current.Environment)
	}
	if current.Hash != older.Hash {
		t.Error("expected the same service identity as the older deployment.environment gives")
	}
}

func TestExtractServiceInfo_NoServiceName(t *testing.T) {
	res, _ := newTestTP(testResource("", "", ""), nil)
	// Build a span from a provider with no service.name
	tp, cap := newTestTP(testResource("", "", ""))
	_ = res
	s := makeSpan(tp, cap, "op", trace.SpanKindInternal)
	if ExtractServiceInfo(s) != nil {
		t.Error("expected nil when service.name is empty")
	}
}

func TestExtractServiceInfo_HashIsDeterministic(t *testing.T) {
	res := testResource("svc", "ns", "env")
	tp1, cap1 := newTestTP(res)
	tp2, cap2 := newTestTP(res)
	s1 := makeSpan(tp1, cap1, "op", trace.SpanKindInternal)
	s2 := makeSpan(tp2, cap2, "op", trace.SpanKindInternal)

	h1 := ExtractServiceInfo(s1).Hash
	h2 := ExtractServiceInfo(s2).Hash
	if h1 != h2 {
		t.Errorf("hashes differ for same service: %s vs %s", h1, h2)
	}
}

// --- ExtractHTTPRouteInfo ---

func TestExtractHTTPRouteInfo_Basic(t *testing.T) {
	res := testResource("svc", "", "")
	tp, cap := newTestTP(res)
	s := makeSpan(tp, cap, "GET /users", trace.SpanKindServer,
		attribute.String("http.route", "/users/:id"),
		attribute.String("http.method", "GET"),
	)
	serviceHash := ExtractServiceInfo(s).Hash

	info := ExtractHTTPRouteInfo(s, serviceHash)
	if info == nil {
		t.Fatal("expected non-nil HTTPRouteInfo")
	}
	if info.Route != "/users/:id" {
		t.Errorf("Route: got %q, want %q", info.Route, "/users/:id")
	}
	if info.Method != "GET" {
		t.Errorf("Method: got %q, want %q", info.Method, "GET")
	}
	if len(info.Hash) != 64 {
		t.Errorf("Hash length: got %d, want 64", len(info.Hash))
	}
}

func TestExtractHTTPRouteInfo_MissingRoute(t *testing.T) {
	res := testResource("svc", "", "")
	tp, cap := newTestTP(res)
	s := makeSpan(tp, cap, "GET", trace.SpanKindServer,
		attribute.String("http.method", "GET"),
	)
	if ExtractHTTPRouteInfo(s, "hash") != nil {
		t.Error("expected nil when http.route is missing")
	}
}

func TestExtractHTTPRouteInfo_MissingMethod(t *testing.T) {
	res := testResource("svc", "", "")
	tp, cap := newTestTP(res)
	s := makeSpan(tp, cap, "op", trace.SpanKindServer,
		attribute.String("http.route", "/users"),
	)
	if ExtractHTTPRouteInfo(s, "hash") != nil {
		t.Error("expected nil when http.method is missing")
	}
}

// --- ExtractHTTPPath ---

func TestExtractHTTPPath_FromTarget(t *testing.T) {
	attrs := []attribute.KeyValue{
		attribute.String("http.target", "/api/users?page=1"),
	}
	if got := ExtractHTTPPath(attrs); got != "/api/users" {
		t.Errorf("got %q, want %q", got, "/api/users")
	}
}

func TestExtractHTTPPath_FromURL(t *testing.T) {
	attrs := []attribute.KeyValue{
		attribute.String("http.url", "https://example.com/api/data"),
	}
	if got := ExtractHTTPPath(attrs); got != "/api/data" {
		t.Errorf("got %q, want %q", got, "/api/data")
	}
}

func TestExtractHTTPPath_Fallback(t *testing.T) {
	if got := ExtractHTTPPath(nil); got != "/" {
		t.Errorf("got %q, want %q", got, "/")
	}
}

// --- ExtractHTTPClientInfo ---

func TestExtractHTTPClientInfo_HTTPS(t *testing.T) {
	res := testResource("svc", "", "")
	tp, cap := newTestTP(res)
	s := makeSpan(tp, cap, "GET", trace.SpanKindClient,
		attribute.String("http.url", "https://api.example.com/data"),
	)
	info := ExtractHTTPClientInfo(s)
	if info == nil {
		t.Fatal("expected non-nil HTTPClientInfo")
	}
	if info.Protocol != "https" {
		t.Errorf("Protocol: got %q, want %q", info.Protocol, "https")
	}
	if info.Host != "api.example.com" {
		t.Errorf("Host: got %q, want %q", info.Host, "api.example.com")
	}
	if info.Port != 443 {
		t.Errorf("Port: got %d, want 443", info.Port)
	}
}

func TestExtractHTTPClientInfo_HTTP_DefaultPort(t *testing.T) {
	res := testResource("svc", "", "")
	tp, cap := newTestTP(res)
	s := makeSpan(tp, cap, "GET", trace.SpanKindClient,
		attribute.String("http.url", "http://example.com/path"),
	)
	info := ExtractHTTPClientInfo(s)
	if info == nil {
		t.Fatal("expected non-nil HTTPClientInfo")
	}
	if info.Port != 80 {
		t.Errorf("Port: got %d, want 80", info.Port)
	}
}

func TestExtractHTTPClientInfo_ExplicitPort(t *testing.T) {
	res := testResource("svc", "", "")
	tp, cap := newTestTP(res)
	s := makeSpan(tp, cap, "GET", trace.SpanKindClient,
		attribute.String("http.url", "https://internal.svc:8443/api"),
	)
	info := ExtractHTTPClientInfo(s)
	if info == nil {
		t.Fatal("expected non-nil")
	}
	if info.Port != 8443 {
		t.Errorf("Port: got %d, want 8443", info.Port)
	}
}

func TestExtractHTTPClientInfo_NoURL(t *testing.T) {
	res := testResource("svc", "", "")
	tp, cap := newTestTP(res)
	s := makeSpan(tp, cap, "GET", trace.SpanKindClient)
	if ExtractHTTPClientInfo(s) != nil {
		t.Error("expected nil when http.url is absent")
	}
}

// --- ExtractDatabaseInfo ---

func TestExtractDatabaseInfo_PostgreSQL(t *testing.T) {
	res := testResource("svc", "", "")
	tp, cap := newTestTP(res)
	s := makeSpan(tp, cap, "SELECT", trace.SpanKindClient,
		attribute.String("db.system", "postgresql"),
		attribute.String("db.connection_string", "postgresql://user:pass@db.host:5432/mydb"),
		attribute.String("db.statement", "SELECT * FROM users"),
	)
	info := ExtractDatabaseInfo(s)
	if info == nil {
		t.Fatal("expected non-nil DatabaseInfo")
	}
	if info.System != "postgresql" {
		t.Errorf("System: got %q, want postgresql", info.System)
	}
	if info.Host != "db.host" {
		t.Errorf("Host: got %q, want db.host", info.Host)
	}
	if info.Port != 5432 {
		t.Errorf("Port: got %d, want 5432", info.Port)
	}
	if info.Name != "mydb" {
		t.Errorf("Name: got %q, want mydb", info.Name)
	}
	if info.Statement != "SELECT * FROM users" {
		t.Errorf("Statement: got %q", info.Statement)
	}
}

func TestExtractDatabaseInfo_IndividualAttributes(t *testing.T) {
	res := testResource("svc", "", "")
	tp, cap := newTestTP(res)
	s := makeSpan(tp, cap, "SELECT", trace.SpanKindClient,
		attribute.String("db.system", "mysql"),
		attribute.String("net.peer.name", "mysql.host"),
		attribute.Int64("net.peer.port", 3306),
		attribute.String("db.name", "appdb"),
	)
	info := ExtractDatabaseInfo(s)
	if info == nil {
		t.Fatal("expected non-nil DatabaseInfo")
	}
	if info.Host != "mysql.host" {
		t.Errorf("Host: got %q, want mysql.host", info.Host)
	}
	if info.Port != 3306 {
		t.Errorf("Port: got %d, want 3306", info.Port)
	}
	if info.Name != "appdb" {
		t.Errorf("Name: got %q, want appdb", info.Name)
	}
}

func TestExtractDatabaseInfo_CurrentSemconv(t *testing.T) {
	res := testResource("svc", "", "")
	tp, cap := newTestTP(res)
	s := makeSpan(tp, cap, "SELECT", trace.SpanKindClient,
		attribute.String("db.system.name", "ibm.db2"),
		attribute.String("db.query.text", "SELECT * FROM orders"),
		attribute.String("server.address", "db2.host"),
		attribute.Int64("server.port", 50000),
		attribute.String("db.namespace", "sales"),
	)
	info := ExtractDatabaseInfo(s)
	if info == nil {
		t.Fatal("expected non-nil DatabaseInfo")
	}
	if info.System != "db2" {
		t.Errorf("System: got %q, want db2", info.System)
	}
	if info.Statement != "SELECT * FROM orders" {
		t.Errorf("Statement: got %q", info.Statement)
	}
	if info.Host != "db2.host" || info.Port != 50000 || info.Name != "sales" {
		t.Errorf("got host %q, port %d, name %q", info.Host, info.Port, info.Name)
	}
}

func TestExtractDatabaseInfo_NoSystem(t *testing.T) {
	res := testResource("svc", "", "")
	tp, cap := newTestTP(res)
	s := makeSpan(tp, cap, "op", trace.SpanKindClient)
	if ExtractDatabaseInfo(s) != nil {
		t.Error("expected nil when db.system is absent")
	}
}

// --- ExtractErrorInfo ---

func TestExtractErrorInfo_ExceptionEvent(t *testing.T) {
	res := testResource("svc", "", "")
	tp, cap := newTestTP(res)
	s := makeSpanWithError(tp, cap, "op", trace.SpanKindServer,
		"connection refused", "NetworkError", "stack trace here")

	info := ExtractErrorInfo(s)
	if info.Message != "connection refused" {
		t.Errorf("Message: got %q", info.Message)
	}
	if info.Type != "NetworkError" {
		t.Errorf("Type: got %q", info.Type)
	}
	if info.Stack != "stack trace here" {
		t.Errorf("Stack: got %q", info.Stack)
	}
}

func TestExtractErrorInfo_NoError(t *testing.T) {
	res := testResource("svc", "", "")
	tp, cap := newTestTP(res)
	s := makeSpan(tp, cap, "op", trace.SpanKindInternal)
	info := ExtractErrorInfo(s)
	if info.Message != "" || info.Type != "" || info.Stack != "" {
		t.Errorf("expected empty ErrorInfo, got %+v", info)
	}
}

// --- GetSpanIDs / GetParentSpanID ---

func TestGetSpanIDs(t *testing.T) {
	res := testResource("svc", "", "")
	tp, cap := newTestTP(res)
	s := makeSpan(tp, cap, "op", trace.SpanKindInternal)

	traceID, spanID := GetSpanIDs(s)
	if len(traceID) != 32 {
		t.Errorf("traceID length: got %d, want 32", len(traceID))
	}
	if len(spanID) != 16 {
		t.Errorf("spanID length: got %d, want 16", len(spanID))
	}
}

func TestGetParentSpanID_NoParent(t *testing.T) {
	res := testResource("svc", "", "")
	tp, cap := newTestTP(res)
	s := makeSpan(tp, cap, "op", trace.SpanKindInternal)
	if id := GetParentSpanID(s); id != "" {
		t.Errorf("expected empty parent span ID, got %q", id)
	}
}

func TestGetParentSpanID_WithParent(t *testing.T) {
	res := testResource("svc", "", "")

	var childSpan sdktrace.ReadOnlySpan
	capture := &captureProcessor{
		// We'll grab spans by name in the test below
	}
	tp, _ := newTestTP(res, capture)

	tracer := tp.Tracer("test")
	ctx, parent := tracer.Start(context.Background(), "parent", trace.WithSpanKind(trace.SpanKindServer))
	_, child := tracer.Start(ctx, "child", trace.WithSpanKind(trace.SpanKindInternal))
	child.End()
	parent.End()
	drainMessages()

	capture.mu.Lock()
	for _, s := range capture.spans {
		if s.Name() == "child" {
			childSpan = s
		}
	}
	capture.mu.Unlock()

	if childSpan == nil {
		t.Fatal("child span not captured")
	}
	parentID := GetParentSpanID(childSpan)
	if len(parentID) != 16 {
		t.Errorf("expected 16-char parent span ID, got %q (len %d)", parentID, len(parentID))
	}
}

// --- CreateHTTPServerObservation ---

func TestCreateHTTPServerObservation(t *testing.T) {
	res := testResource("svc", "", "")
	tp, cap := newTestTP(res)
	s := makeSpan(tp, cap, "GET /users", trace.SpanKindServer,
		attribute.String("http.route", "/users"),
		attribute.String("http.method", "GET"),
		attribute.String("http.target", "/users?page=1"),
		attribute.Int64("http.status_code", 200),
		attribute.String("http.flavor", "1.1"),
		attribute.String("http.user_agent", "Mozilla/5.0"),
	)
	traceID, spanID := GetSpanIDs(s)
	obs := CreateHTTPServerObservation(s, "route-hash", traceID, spanID)

	if obs.Type != "http-server" {
		t.Errorf("Type: got %q", obs.Type)
	}
	if obs.Subject != "route-hash" {
		t.Errorf("Subject: got %q", obs.Subject)
	}
	if obs.SpanID != spanID {
		t.Errorf("SpanID: got %q, want %q", obs.SpanID, spanID)
	}
	if obs.TraceID != traceID {
		t.Errorf("TraceID: got %q, want %q", obs.TraceID, traceID)
	}
	if obs.Path != "/users" {
		t.Errorf("Path: got %q, want /users", obs.Path)
	}
	if obs.Status != 200 {
		t.Errorf("Status: got %d, want 200", obs.Status)
	}
	if obs.HttpVersion == nil || *obs.HttpVersion != "1.1" {
		t.Errorf("HttpVersion: got %v", obs.HttpVersion)
	}
	if obs.UserAgent == nil || *obs.UserAgent != "Mozilla/5.0" {
		t.Errorf("UserAgent: got %v", obs.UserAgent)
	}
}

func TestCreateHTTPServerObservation_WithError(t *testing.T) {
	res := testResource("svc", "", "")
	tp, cap := newTestTP(res)
	s := makeSpanWithError(tp, cap, "GET /api", trace.SpanKindServer,
		"internal error", "ServerError", "trace...",
		attribute.String("http.route", "/api"),
		attribute.String("http.method", "GET"),
	)
	traceID, spanID := GetSpanIDs(s)
	obs := CreateHTTPServerObservation(s, "hash", traceID, spanID)

	if obs.ErrorMessage == nil || *obs.ErrorMessage != "internal error" {
		t.Errorf("ErrorMessage: got %v", obs.ErrorMessage)
	}
	if obs.ErrorType == nil || *obs.ErrorType != "ServerError" {
		t.Errorf("ErrorType: got %v", obs.ErrorType)
	}
}

// --- CreateHTTPClientObservation ---

func TestCreateHTTPClientObservation(t *testing.T) {
	res := testResource("svc", "", "")
	tp, cap := newTestTP(res)
	s := makeSpan(tp, cap, "GET", trace.SpanKindClient,
		attribute.String("http.url", "https://api.example.com/data"),
		attribute.String("http.method", "GET"),
		attribute.Int64("http.status_code", 404),
	)
	traceID, spanID := GetSpanIDs(s)
	obs := CreateHTTPClientObservation(s, "req-hash", "/data", "GET", traceID, spanID)

	if obs.Type != "http-client" {
		t.Errorf("Type: got %q", obs.Type)
	}
	if obs.Subject != "req-hash" {
		t.Errorf("Subject: got %q", obs.Subject)
	}
	if obs.Path != "/data" {
		t.Errorf("Path: got %q", obs.Path)
	}
	if obs.Method != "GET" {
		t.Errorf("Method: got %q", obs.Method)
	}
	if obs.SpanID != spanID {
		t.Errorf("SpanID mismatch")
	}
	if obs.TraceID != traceID {
		t.Errorf("TraceID mismatch")
	}
	if obs.Status == nil || *obs.Status != 404 {
		t.Errorf("Status: got %v, want 404", obs.Status)
	}
}
