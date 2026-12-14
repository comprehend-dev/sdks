package collector

import (
	"testing"

	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/ptrace"
)

func dbSpan(attrs map[string]any) ptrace.Span {
	span := ptrace.NewSpan()
	if err := span.Attributes().FromRaw(attrs); err != nil {
		panic(err)
	}
	return span
}

func TestExtractDatabaseInfoFromPdata_OlderSemconv(t *testing.T) {
	info := extractDatabaseInfoFromPdata(dbSpan(map[string]any{
		"db.system":     "postgresql",
		"db.statement":  "SELECT 1",
		"net.peer.name": "db.host",
		"db.name":       "mydb",
	}))
	if info == nil {
		t.Fatal("expected non-nil DatabaseInfo")
	}
	if info.System != "postgresql" || info.Statement != "SELECT 1" || info.Host != "db.host" || info.Name != "mydb" {
		t.Errorf("got %+v", info)
	}
}

func TestExtractDatabaseInfoFromPdata_CurrentSemconv(t *testing.T) {
	info := extractDatabaseInfoFromPdata(dbSpan(map[string]any{
		"db.system.name": "microsoft.sql_server",
		"db.query.text":  "SELECT 2",
		"server.address": "sql.host",
		"server.port":    int64(1433),
		"db.namespace":   "app",
	}))
	if info == nil {
		t.Fatal("expected non-nil DatabaseInfo")
	}
	if info.System != "mssql" {
		t.Errorf("System: got %q, want mssql", info.System)
	}
	if info.Statement != "SELECT 2" {
		t.Errorf("Statement: got %q", info.Statement)
	}
	if info.Host != "sql.host" || info.Port != 1433 || info.Name != "app" {
		t.Errorf("got host %q, port %d, name %q", info.Host, info.Port, info.Name)
	}
	if info.Hash != hashIDString("database:mssql:sql.host:1433:app") {
		t.Error("expected the same identity as the older mssql name gives")
	}
}

func TestExtractDatabaseInfoFromPdata_NoSystem(t *testing.T) {
	if extractDatabaseInfoFromPdata(dbSpan(map[string]any{"db.query.text": "SELECT 1"})) != nil {
		t.Error("expected nil without db.system.name or db.system")
	}
}

func TestServiceIdentityFromPdata_CurrentSemconvEnvironment(t *testing.T) {
	resourceWith := func(attrs map[string]any) pcommon.Resource {
		res := pcommon.NewResource()
		if err := res.Attributes().FromRaw(attrs); err != nil {
			t.Fatal(err)
		}
		return res
	}
	older := resourceWith(map[string]any{
		"service.name": "svc", "service.namespace": "ns", "deployment.environment": "prod",
	})
	current := resourceWith(map[string]any{
		"service.name": "svc", "service.namespace": "ns",
		"deployment.environment.name": "prod", "deployment.environment": "staging",
	})

	olderInfo := extractServiceInfoFromPdata(older.Attributes())
	currentInfo := extractServiceInfoFromPdata(current.Attributes())
	if currentInfo == nil || olderInfo == nil {
		t.Fatal("expected non-nil ServiceInfo")
	}
	if currentInfo.Environment != "prod" {
		t.Errorf("Environment: got %q, want prod", currentInfo.Environment)
	}
	if currentInfo.Hash != olderInfo.Hash {
		t.Error("expected the same service identity as the older deployment.environment gives")
	}
	if getServiceSubjectFromPdataResource(current) != currentInfo.Hash {
		t.Error("expected metrics to be attributed to the same service as spans")
	}
}

func httpSpan(kind ptrace.SpanKind, attrs map[string]any) ptrace.Span {
	span := dbSpan(attrs)
	span.SetKind(kind)
	return span
}

func TestHTTPFromPdata_CurrentSemconv(t *testing.T) {
	server := httpSpan(ptrace.SpanKindServer, map[string]any{
		"http.route":                "/users/{id}",
		"http.request.method":       "GET",
		"http.response.status_code": int64(200),
		"url.path":                  "/users/42",
		"network.protocol.version":  "1.1",
		"user_agent.original":       "test-agent",
		"http.request.body.size":    int64(12),
		"http.response.body.size":   int64(34),
	})
	obs := createHTTPServerObservationFromPdata(server, "route", "trace", "span")
	if obs.Path != "/users/42" || obs.Status != 200 {
		t.Errorf("got path %q, status %d", obs.Path, obs.Status)
	}
	if obs.HttpVersion == nil || *obs.HttpVersion != "1.1" || obs.UserAgent == nil || *obs.UserAgent != "test-agent" {
		t.Errorf("got version %v, user agent %v", obs.HttpVersion, obs.UserAgent)
	}
	if obs.RequestBytes == nil || *obs.RequestBytes != 12 || obs.ResponseBytes == nil || *obs.ResponseBytes != 34 {
		t.Errorf("got request bytes %v, response bytes %v", obs.RequestBytes, obs.ResponseBytes)
	}

	client := httpSpan(ptrace.SpanKindClient, map[string]any{
		"url.full":                  "https://api.example.com:8443/data",
		"http.request.method":       "POST",
		"http.response.status_code": int64(201),
	})
	info := extractHTTPClientInfoFromPdata(client)
	if info == nil || info.Host != "api.example.com" || info.Port != 8443 {
		t.Fatalf("got %+v", info)
	}
	clientObs := createHTTPClientObservationFromPdata(client, "req", "/data", "POST", "trace", "span")
	if clientObs.Status == nil || *clientObs.Status != 201 {
		t.Errorf("Status: got %v", clientObs.Status)
	}
}
