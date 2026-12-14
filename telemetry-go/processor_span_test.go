package telemetry

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

// newTestProcessor creates a processor backed by a test connection, and returns both
func newTestProcessor() (*Processor, *WebSocketConnection) {
	wsc := newTestConnection()
	p := newProcessor(wsc)
	return p, wsc
}

// helper: build a tp+processor+conn trio and emit spans through all three
type testEnv struct {
	tp   *sdktrace.TracerProvider
	cap  *captureProcessor
	p    *Processor
	conn *WebSocketConnection
}

func newTestEnv(serviceName, namespace, env string) *testEnv {
	res := testResource(serviceName, namespace, env)
	conn := newTestConnection()
	p := newProcessor(conn)
	tp, cap := newTestTP(res, p)
	return &testEnv{tp: tp, cap: cap, p: p, conn: conn}
}

func (e *testEnv) close() {
	e.tp.Shutdown(context.Background())
	e.conn.Close()
}

// --- Service discovery ---

func TestProcessorServiceDiscovery(t *testing.T) {
	env := newTestEnv("my-svc", "production", "prod")
	defer env.close()

	makeSpan(env.tp, env.cap, "op", trace.SpanKindInternal)
	drainMessages()

	svcHash := hashIDString("service:my-svc:production:prod")
	msg := getObservedEntity(env.conn, svcHash)
	if msg == nil {
		t.Fatal("expected NewObservedServiceMessage in queue")
	}
	svcMsg := msg.(*NewObservedServiceMessage)
	if svcMsg.Name != "my-svc" {
		t.Errorf("Name: got %q", svcMsg.Name)
	}
	if svcMsg.Namespace == nil || *svcMsg.Namespace != "production" {
		t.Errorf("Namespace: got %v", svcMsg.Namespace)
	}
	if svcMsg.Environment == nil || *svcMsg.Environment != "prod" {
		t.Errorf("Environment: got %v", svcMsg.Environment)
	}
}

func TestProcessorServiceDiscovery_NoDuplicates(t *testing.T) {
	env := newTestEnv("my-svc", "", "")
	defer env.close()

	makeSpan(env.tp, env.cap, "op1", trace.SpanKindInternal)
	makeSpan(env.tp, env.cap, "op2", trace.SpanKindInternal)
	drainMessages()

	svcHash := hashIDString("service:my-svc::")
	// Only one entity message per hash
	count := 0
	for _, data := range allPending(env.conn) {
		if strings.Contains(string(data), `"hash":"`+svcHash+`"`) {
			count++
		}
	}
	if count != 1 {
		t.Errorf("expected 1 service entity, got %d", count)
	}
}

func TestProcessorServiceDiscovery_NoServiceName(t *testing.T) {
	res := testResource("", "", "")
	conn := newTestConnection()
	p := newProcessor(conn)
	tp, cap := newTestTP(res, p)
	defer tp.Shutdown(context.Background())
	defer conn.Close()

	makeSpan(tp, cap, "op", trace.SpanKindInternal)
	drainMessages()

	env := &testEnv{conn: conn}
	if len(pendingWith[NewObservedServiceMessage](env.conn, "new-entity")) != 0 {
		t.Error("expected no entities sent when service.name is absent")
	}
}

func TestProcessorSetsProcessContext(t *testing.T) {
	env := newTestEnv("ctx-svc", "ns", "")
	defer env.close()

	makeSpan(env.tp, env.cap, "op", trace.SpanKindInternal)
	drainMessages()

	expected := hashIDString("service:ctx-svc:ns:")

	env.conn.mu.RLock()
	ctx := env.conn.processContexts[expected]
	env.conn.mu.RUnlock()

	if ctx == nil {
		t.Fatal("expected processContext to be set")
	}
	if ctx.serviceEntityHash != expected {
		t.Errorf("serviceEntityHash: got %q, want %q", ctx.serviceEntityHash, expected)
	}
	if ctx.resources["service.name"] != "ctx-svc" {
		t.Errorf("resources missing service.name")
	}
}

// --- HTTP route processing ---

func TestProcessorHTTPRoute(t *testing.T) {
	env := newTestEnv("svc", "", "")
	defer env.close()

	makeSpan(env.tp, env.cap, "GET /users", trace.SpanKindServer,
		attribute.String("http.route", "/users/:id"),
		attribute.String("http.method", "GET"),
		attribute.Int64("http.status_code", 200),
	)
	drainMessages()

	svcHash := hashIDString("service:svc::")
	routeHash := hashIDString("http-route:" + svcHash + ":GET:/users/:id")

	route := getObservedEntity(env.conn, routeHash)
	if route == nil {
		t.Fatal("expected NewObservedHttpRouteMessage")
	}
	routeMsg := route.(*NewObservedHttpRouteMessage)
	if routeMsg.Method != "GET" {
		t.Errorf("Method: got %q", routeMsg.Method)
	}
	if routeMsg.Route != "/users/:id" {
		t.Errorf("Route: got %q", routeMsg.Route)
	}
	if routeMsg.Parent != svcHash {
		t.Errorf("Parent: got %q, want %q", routeMsg.Parent, svcHash)
	}

	// Observation was sent
	if countObservations(env.conn) == 0 {
		t.Error("expected HTTP server observation")
	}
	obs := firstObservation(env.conn)
	if obs == nil || len(obs.Observations) == 0 {
		t.Fatal("expected observation in message")
	}
	serverObs := obs.Observations[0].(*HttpServerObservation)
	if serverObs.SpanID == "" {
		t.Error("expected non-empty SpanID")
	}
	if serverObs.TraceID == "" {
		t.Error("expected non-empty TraceID")
	}
}

func TestProcessorHTTPRoute_NoDuplicates(t *testing.T) {
	env := newTestEnv("svc", "", "")
	defer env.close()

	for i := 0; i < 3; i++ {
		makeSpan(env.tp, env.cap, "GET /users", trace.SpanKindServer,
			attribute.String("http.route", "/users"),
			attribute.String("http.method", "GET"),
		)
	}
	drainMessages()

	svcHash := hashIDString("service:svc::")
	routeHash := hashIDString("http-route:" + svcHash + ":GET:/users")

	route := getObservedEntity(env.conn, routeHash)
	if route == nil {
		t.Error("expected route entity")
	}
	// Three observations, one route entity
	if countObservations(env.conn) != 3 {
		t.Errorf("expected 3 observations, got %d", countObservations(env.conn))
	}
}

// --- HTTP client processing ---

func TestProcessorHTTPClient(t *testing.T) {
	env := newTestEnv("svc", "", "")
	defer env.close()

	makeSpan(env.tp, env.cap, "GET", trace.SpanKindClient,
		attribute.String("http.url", "https://api.example.com/data"),
		attribute.String("http.method", "GET"),
		attribute.Int64("http.status_code", 200),
	)
	drainMessages()

	svcHash := hashIDString("service:svc::")
	httpSvcHash := hashIDString("http-service:https:api.example.com:443")
	reqHash := hashIDString("http-request:" + svcHash + ":" + httpSvcHash)

	if getObservedEntity(env.conn, httpSvcHash) == nil {
		t.Error("expected NewObservedHttpServiceMessage")
	}
	if getObservedEntity(env.conn, reqHash) == nil {
		t.Error("expected NewObservedHttpRequestMessage")
	}
	if countObservations(env.conn) == 0 {
		t.Error("expected HTTP client observation")
	}
	obs := firstObservation(env.conn)
	clientObs := obs.Observations[0].(*HttpClientObservation)
	if clientObs.Type != "http-client" {
		t.Errorf("Type: got %q", clientObs.Type)
	}
	if clientObs.SpanID == "" {
		t.Error("expected non-empty SpanID")
	}
	if clientObs.TraceID == "" {
		t.Error("expected non-empty TraceID")
	}
}

// The attributes current instrumentation, such as otelhttp, emits under the stable HTTP conventions.
func TestProcessorHTTPRoute_CurrentSemconv(t *testing.T) {
	env := newTestEnv("svc", "", "")
	defer env.close()

	makeSpan(env.tp, env.cap, "GET /users/{id}", trace.SpanKindServer,
		attribute.String("http.route", "/users/{id}"),
		attribute.String("http.request.method", "GET"),
		attribute.Int64("http.response.status_code", 200),
		attribute.String("url.path", "/users/42"),
		attribute.String("network.protocol.version", "1.1"),
		attribute.String("user_agent.original", "test-agent"),
		attribute.Int64("http.request.body.size", 12),
		attribute.Int64("http.response.body.size", 34),
	)
	drainMessages()

	svcHash := hashIDString("service:svc::")
	routeHash := hashIDString("http-route:" + svcHash + ":GET:/users/{id}")
	if getObservedEntity(env.conn, routeHash) == nil {
		t.Fatal("expected NewObservedHttpRouteMessage")
	}
	obs := firstObservation(env.conn)
	if obs == nil || len(obs.Observations) == 0 {
		t.Fatal("expected observation in message")
	}
	serverObs := obs.Observations[0].(*HttpServerObservation)
	if serverObs.Path != "/users/42" || serverObs.Status != 200 {
		t.Errorf("got path %q, status %d", serverObs.Path, serverObs.Status)
	}
	if serverObs.HttpVersion == nil || *serverObs.HttpVersion != "1.1" {
		t.Errorf("HttpVersion: got %v", serverObs.HttpVersion)
	}
	if serverObs.UserAgent == nil || *serverObs.UserAgent != "test-agent" {
		t.Errorf("UserAgent: got %v", serverObs.UserAgent)
	}
	if serverObs.RequestBytes == nil || *serverObs.RequestBytes != 12 || serverObs.ResponseBytes == nil || *serverObs.ResponseBytes != 34 {
		t.Errorf("got request bytes %v, response bytes %v", serverObs.RequestBytes, serverObs.ResponseBytes)
	}
}

func TestProcessorHTTPClient_CurrentSemconv(t *testing.T) {
	env := newTestEnv("svc", "", "")
	defer env.close()

	makeSpan(env.tp, env.cap, "HTTP GET", trace.SpanKindClient,
		attribute.String("url.full", "https://api.example.com/data?page=2"),
		attribute.String("http.request.method", "GET"),
		attribute.Int64("http.response.status_code", 503),
		attribute.String("network.protocol.version", "2"),
	)
	drainMessages()

	svcHash := hashIDString("service:svc::")
	httpSvcHash := hashIDString("http-service:https:api.example.com:443")
	if getObservedEntity(env.conn, httpSvcHash) == nil {
		t.Error("expected NewObservedHttpServiceMessage")
	}
	if getObservedEntity(env.conn, hashIDString("http-request:"+svcHash+":"+httpSvcHash)) == nil {
		t.Error("expected NewObservedHttpRequestMessage")
	}
	obs := firstObservation(env.conn)
	if obs == nil || len(obs.Observations) == 0 {
		t.Fatal("expected HTTP client observation")
	}
	clientObs := obs.Observations[0].(*HttpClientObservation)
	if clientObs.Method != "GET" || clientObs.Path != "/data" {
		t.Errorf("got method %q, path %q", clientObs.Method, clientObs.Path)
	}
	if clientObs.Status == nil || *clientObs.Status != 503 {
		t.Errorf("Status: got %v", clientObs.Status)
	}
	if clientObs.HttpVersion == nil || *clientObs.HttpVersion != "2" {
		t.Errorf("HttpVersion: got %v", clientObs.HttpVersion)
	}
}

// --- Database processing ---

func TestProcessorDatabase_SQL_SendsQueryMessage(t *testing.T) {
	env := newTestEnv("svc", "", "")
	defer env.close()

	makeSpan(env.tp, env.cap, "SELECT", trace.SpanKindClient,
		attribute.String("db.system", "postgresql"),
		attribute.String("db.statement", "SELECT * FROM users WHERE id = $1"),
		attribute.String("net.peer.name", "db.host"),
		attribute.Int64("net.peer.port", 5432),
		attribute.String("db.name", "mydb"),
		attribute.Int64("db.response.returned_rows", 5),
	)
	drainMessages()

	if countDbQueries(env.conn) == 0 {
		t.Fatal("expected DatabaseQueryMessage for SQL database")
	}
	q := firstDbQuery(env.conn)
	if q.Query != "SELECT * FROM users WHERE id = $1" {
		t.Errorf("Query: got %q", q.Query)
	}
	if q.TraceID == nil || *q.TraceID == "" {
		t.Error("expected TraceID in db query")
	}
	if q.SpanID == nil || *q.SpanID == "" {
		t.Error("expected SpanID in db query")
	}
	if q.ReturnedRows == nil || *q.ReturnedRows != 5 {
		t.Errorf("ReturnedRows: got %v", q.ReturnedRows)
	}
}

func TestProcessorDatabase_CurrentSemconv_SendsQueryMessage(t *testing.T) {
	env := newTestEnv("svc", "", "")
	defer env.close()

	makeSpan(env.tp, env.cap, "SELECT", trace.SpanKindClient,
		attribute.String("db.system.name", "postgresql"),
		attribute.String("db.query.text", "SELECT * FROM users WHERE id = $1"),
		attribute.String("server.address", "db.host"),
		attribute.Int64("server.port", 5432),
		attribute.String("db.namespace", "mydb"),
	)
	drainMessages()

	if countDbQueries(env.conn) == 0 {
		t.Fatal("expected DatabaseQueryMessage for SQL database using current semantic conventions")
	}
	if q := firstDbQuery(env.conn); q.Query != "SELECT * FROM users WHERE id = $1" {
		t.Errorf("Query: got %q", q.Query)
	}
	if getObservedEntity(env.conn, hashIDString("database:postgresql:db.host:5432:mydb")) == nil {
		t.Error("expected database entity to be discovered")
	}
}

func TestProcessorDatabase_RenamedSystem_KeepsOlderIdentity(t *testing.T) {
	env := newTestEnv("svc", "", "")
	defer env.close()

	makeSpan(env.tp, env.cap, "SELECT", trace.SpanKindClient,
		attribute.String("db.system.name", "microsoft.sql_server"),
		attribute.String("db.query.text", "SELECT 1"),
		attribute.String("server.address", "sql.host"),
	)
	drainMessages()

	if getObservedEntity(env.conn, hashIDString("database:mssql:sql.host::")) == nil {
		t.Error("expected microsoft.sql_server to be identified as mssql")
	}
	if countDbQueries(env.conn) == 0 {
		t.Error("expected DatabaseQueryMessage for microsoft.sql_server")
	}
}

func TestProcessorDatabase_NoSQL_NoQueryMessage(t *testing.T) {
	env := newTestEnv("svc", "", "")
	defer env.close()

	makeSpan(env.tp, env.cap, "find", trace.SpanKindClient,
		attribute.String("db.system", "mongodb"),
		attribute.String("db.statement", "db.users.find({})"),
		attribute.String("net.peer.name", "mongo.host"),
	)
	drainMessages()

	if countDbQueries(env.conn) != 0 {
		t.Error("expected no DatabaseQueryMessage for NoSQL database")
	}
	// But DB entity should still be discovered
	dbHash := hashIDString("database:mongodb:mongo.host::")
	if getObservedEntity(env.conn, dbHash) == nil {
		t.Error("expected database entity to be discovered")
	}
}

func TestProcessorDatabase_SQL_NoStatement_NoQueryMessage(t *testing.T) {
	env := newTestEnv("svc", "", "")
	defer env.close()

	makeSpan(env.tp, env.cap, "query", trace.SpanKindClient,
		attribute.String("db.system", "postgresql"),
		attribute.String("net.peer.name", "db.host"),
	)
	drainMessages()

	if countDbQueries(env.conn) != 0 {
		t.Error("expected no DatabaseQueryMessage when db.statement is absent")
	}
}

func TestProcessorDatabase_ConnectionStringNotSent(t *testing.T) {
	env := newTestEnv("svc", "", "")
	defer env.close()

	makeSpan(env.tp, env.cap, "query", trace.SpanKindClient,
		attribute.String("db.system", "postgresql"),
		attribute.String("db.connection_string", "postgresql://app:s3cret@db.internal:5432/orders"),
	)
	drainMessages()

	dbHash := hashIDString("database:postgresql:db.internal:5432:orders")
	if getObservedEntity(env.conn, dbHash) == nil {
		t.Error("expected the database to be taken from the connection string")
	}

	sent := bytes.Join(allPending(env.conn), []byte("\n"))
	if !strings.Contains(string(sent), `"user":"app"`) {
		t.Errorf("expected the user to be sent, got %s", sent)
	}
	if strings.Contains(string(sent), "s3cret") || strings.Contains(string(sent), `"connection"`) {
		t.Errorf("expected no connection string to be sent, got %s", sent)
	}
}

// --- Trace span reporting ---

func TestProcessorTraceSpanReportedForEverySpan(t *testing.T) {
	env := newTestEnv("svc", "", "")
	defer env.close()

	makeSpan(env.tp, env.cap, "op1", trace.SpanKindInternal)
	makeSpan(env.tp, env.cap, "op2", trace.SpanKindServer,
		attribute.String("http.route", "/x"),
		attribute.String("http.method", "POST"),
	)
	makeSpan(env.tp, env.cap, "op3", trace.SpanKindClient,
		attribute.String("db.system", "postgresql"),
		attribute.String("db.statement", "SELECT 1"),
		attribute.String("net.peer.name", "host"),
	)
	drainMessages()

	if countTraceSpans(env.conn) != 3 {
		t.Errorf("expected 3 TraceSpansMessages, got %d", countTraceSpans(env.conn))
	}
}

func TestProcessorTraceSpan_ParentID(t *testing.T) {
	env := newTestEnv("svc", "", "")
	defer env.close()

	tracer := env.tp.Tracer("test")
	ctx, parent := tracer.Start(context.Background(), "parent", trace.WithSpanKind(trace.SpanKindServer),
		trace.WithAttributes(
			attribute.String("http.route", "/x"),
			attribute.String("http.method", "GET"),
		))
	_, child := tracer.Start(ctx, "child", trace.WithSpanKind(trace.SpanKindInternal))
	child.End()
	parent.End()
	drainMessages()

	// Find a trace span with a non-empty parent
	var parentFound bool
	for _, msg := range pendingWith[TraceSpansMessage](env.conn, "tracespans") {
		for _, ts := range msg.Data {
			if ts.Parent != "" {
				parentFound = true
			}
		}
	}

	if !parentFound {
		t.Error("expected at least one TraceSpan with a non-empty Parent")
	}
}

// --- Custom span matching ---

func TestProcessorCustomSpanMatching_TypeRule(t *testing.T) {
	env := newTestEnv("svc", "", "")
	defer env.close()

	env.p.UpdateCustomMetrics([]CustomMetricSpecification{
		{
			Type:    "span",
			Subject: "custom-subject",
			Rule:    &SpanMatcherRule{Kind: "type", Value: "server"},
		},
	})

	makeSpan(env.tp, env.cap, "GET /users", trace.SpanKindServer,
		attribute.String("http.route", "/users"),
		attribute.String("http.method", "GET"),
	)
	drainMessages()

	// Should have an observation with custom type
	found := false
	for _, msg := range pendingObservations(env.conn) {
		for _, o := range msg.Observations {
			if co, ok := o.(*CustomObservation); ok && co.Subject == "custom-subject" {
				found = true
			}
		}
	}

	if !found {
		t.Error("expected CustomObservation for matching server span")
	}
}

func TestProcessorCustomSpanMatching_DoesNotMatchOtherKind(t *testing.T) {
	env := newTestEnv("svc", "", "")
	defer env.close()

	env.p.UpdateCustomMetrics([]CustomMetricSpecification{
		{
			Type:    "span",
			Subject: "custom-subject",
			Rule:    &SpanMatcherRule{Kind: "type", Value: "server"},
		},
	})

	makeSpan(env.tp, env.cap, "op", trace.SpanKindInternal)
	drainMessages()

	for _, msg := range pendingObservations(env.conn) {
		for _, o := range msg.Observations {
			if _, ok := o.(*CustomObservation); ok {
				t.Error("expected no CustomObservation for internal span")
				return
			}
		}
	}
}

// --- matchSpanRule ---

func TestMatchSpanRule_Type(t *testing.T) {
	res := testResource("svc", "", "")
	tp, cap := newTestTP(res)

	server := makeSpan(tp, cap, "op", trace.SpanKindServer)
	client := makeSpan(tp, cap, "op", trace.SpanKindClient)
	internal := makeSpan(tp, cap, "op", trace.SpanKindInternal)

	if !matchSpanRule(server, SpanMatcherRule{Kind: "type", Value: "server"}) {
		t.Error("server span should match type:server")
	}
	if matchSpanRule(client, SpanMatcherRule{Kind: "type", Value: "server"}) {
		t.Error("client span should not match type:server")
	}
	if !matchSpanRule(client, SpanMatcherRule{Kind: "type", Value: "client"}) {
		t.Error("client span should match type:client")
	}
	if !matchSpanRule(internal, SpanMatcherRule{Kind: "type", Value: "internal"}) {
		t.Error("internal span should match type:internal")
	}
}

func TestMatchSpanRule_AttributePresent(t *testing.T) {
	res := testResource("svc", "", "")
	tp, cap := newTestTP(res)

	s := makeSpan(tp, cap, "op", trace.SpanKindInternal,
		attribute.String("db.system", "postgresql"),
	)
	rule := SpanMatcherRule{Kind: "attribute-present", Key: "db.system"}
	if !matchSpanRule(s, rule) {
		t.Error("expected match for present attribute")
	}
	if matchSpanRule(s, SpanMatcherRule{Kind: "attribute-present", Key: "missing.key"}) {
		t.Error("expected no match for absent attribute")
	}
}

func TestMatchSpanRule_AttributeAbsent(t *testing.T) {
	res := testResource("svc", "", "")
	tp, cap := newTestTP(res)

	s := makeSpan(tp, cap, "op", trace.SpanKindInternal,
		attribute.String("db.system", "postgresql"),
	)
	if !matchSpanRule(s, SpanMatcherRule{Kind: "attribute-absent", Key: "missing.key"}) {
		t.Error("expected match for absent attribute")
	}
	if matchSpanRule(s, SpanMatcherRule{Kind: "attribute-absent", Key: "db.system"}) {
		t.Error("expected no match when attribute is present")
	}
}

func TestMatchSpanRule_AttributeEquals(t *testing.T) {
	res := testResource("svc", "", "")
	tp, cap := newTestTP(res)

	s := makeSpan(tp, cap, "op", trace.SpanKindInternal,
		attribute.String("db.system", "postgresql"),
	)
	if !matchSpanRule(s, SpanMatcherRule{Kind: "attribute-equals", Key: "db.system", Value: "postgresql"}) {
		t.Error("expected equals match")
	}
	if matchSpanRule(s, SpanMatcherRule{Kind: "attribute-equals", Key: "db.system", Value: "mysql"}) {
		t.Error("expected no match for wrong value")
	}
}

func TestMatchSpanRule_AttributeNotEquals(t *testing.T) {
	res := testResource("svc", "", "")
	tp, cap := newTestTP(res)

	s := makeSpan(tp, cap, "op", trace.SpanKindInternal,
		attribute.String("db.system", "postgresql"),
	)
	if !matchSpanRule(s, SpanMatcherRule{Kind: "attribute-not-equals", Key: "db.system", Value: "mysql"}) {
		t.Error("expected not-equals match")
	}
	if matchSpanRule(s, SpanMatcherRule{Kind: "attribute-not-equals", Key: "db.system", Value: "postgresql"}) {
		t.Error("expected no match when value equals")
	}
}

func TestMatchSpanRule_All(t *testing.T) {
	res := testResource("svc", "", "")
	tp, cap := newTestTP(res)

	s := makeSpan(tp, cap, "op", trace.SpanKindServer,
		attribute.String("db.system", "postgresql"),
	)
	all := SpanMatcherRule{
		Kind: "all",
		Rules: []SpanMatcherRule{
			{Kind: "type", Value: "server"},
			{Kind: "attribute-present", Key: "db.system"},
		},
	}
	if !matchSpanRule(s, all) {
		t.Error("expected all rule to match")
	}
	allFail := SpanMatcherRule{
		Kind: "all",
		Rules: []SpanMatcherRule{
			{Kind: "type", Value: "server"},
			{Kind: "attribute-present", Key: "missing.key"},
		},
	}
	if matchSpanRule(s, allFail) {
		t.Error("expected all rule to fail when one sub-rule fails")
	}
}

func TestMatchSpanRule_Any(t *testing.T) {
	res := testResource("svc", "", "")
	tp, cap := newTestTP(res)

	s := makeSpan(tp, cap, "op", trace.SpanKindServer)
	any := SpanMatcherRule{
		Kind: "any",
		Rules: []SpanMatcherRule{
			{Kind: "type", Value: "client"},
			{Kind: "type", Value: "server"},
		},
	}
	if !matchSpanRule(s, any) {
		t.Error("expected any rule to match")
	}
	anyFail := SpanMatcherRule{
		Kind: "any",
		Rules: []SpanMatcherRule{
			{Kind: "type", Value: "client"},
			{Kind: "type", Value: "internal"},
		},
	}
	if matchSpanRule(s, anyFail) {
		t.Error("expected any rule to fail")
	}
}

func TestMatchSpanRule_Nested(t *testing.T) {
	res := testResource("svc", "", "")
	tp, cap := newTestTP(res)

	s := makeSpan(tp, cap, "op", trace.SpanKindClient,
		attribute.String("db.system", "postgresql"),
		attribute.String("http.url", "https://x.com"),
	)
	// (client AND db.system=postgresql) OR http.url present
	nested := SpanMatcherRule{
		Kind: "any",
		Rules: []SpanMatcherRule{
			{
				Kind: "all",
				Rules: []SpanMatcherRule{
					{Kind: "type", Value: "client"},
					{Kind: "attribute-equals", Key: "db.system", Value: "postgresql"},
				},
			},
			{Kind: "attribute-present", Key: "some.other.key"},
		},
	}
	if !matchSpanRule(s, nested) {
		t.Error("expected nested rule to match")
	}
}
