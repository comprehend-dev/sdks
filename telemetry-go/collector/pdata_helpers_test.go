package collector

import (
	"testing"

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
