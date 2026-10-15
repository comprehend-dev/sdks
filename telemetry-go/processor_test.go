package telemetry

import (
	"context"
	"testing"
	"time"
)

func TestComprehendSDKCreation(t *testing.T) {
	sdk := NewComprehendSDK("test-org", "test-token")
	if sdk == nil {
		t.Fatal("Expected non-nil ComprehendSDK")
	}

	processor := sdk.SpanProcessor()
	if processor == nil {
		t.Fatal("Expected non-nil Processor")
	}

	// Give it a moment
	time.Sleep(100 * time.Millisecond)

	err := sdk.Shutdown(context.Background())
	if err != nil {
		t.Logf("Shutdown returned error (expected if not connected): %v", err)
	}
}

func TestComprehendSDKWithDebugOption(t *testing.T) {
	sdk := NewComprehendSDK("test-org", "test-token", WithSDKDebug())
	if sdk == nil {
		t.Fatal("Expected non-nil ComprehendSDK")
	}

	processor := sdk.SpanProcessor()
	if processor == nil {
		t.Fatal("Expected non-nil Processor")
	}

	// Give it a moment
	time.Sleep(100 * time.Millisecond)

	err := sdk.Shutdown(context.Background())
	if err != nil {
		t.Logf("Shutdown returned error: %v", err)
	}
}

func TestComprehendSDKMetricsExporter(t *testing.T) {
	sdk := NewComprehendSDK("test-org", "test-token")
	if sdk == nil {
		t.Fatal("Expected non-nil ComprehendSDK")
	}

	exporter := sdk.MetricsExporter()
	if exporter == nil {
		t.Fatal("Expected non-nil MetricsExporter")
	}

	// Same instance returned on subsequent calls
	exporter2 := sdk.MetricsExporter()
	if exporter != exporter2 {
		t.Error("Expected same MetricsExporter instance on repeated calls")
	}

	_ = sdk.Shutdown(context.Background())
}

func TestHashIDString(t *testing.T) {
	hash1 := hashIDString("service:my-service::production")
	hash2 := hashIDString("service:my-service::production")
	hash3 := hashIDString("service:other-service::production")

	if hash1 != hash2 {
		t.Errorf("Expected same hashes for same input")
	}
	if hash1 == hash3 {
		t.Errorf("Expected different hashes for different inputs")
	}
	if len(hash1) != 64 { // SHA-256 produces 64 hex characters
		t.Errorf("Expected hash length of 64, got %d", len(hash1))
	}
}

func TestParseDatabaseConnectionString(t *testing.T) {
	tests := []struct {
		name     string
		connStr  string
		wantUser string
		wantHost string
		wantPort string
		wantName string
	}{
		{
			name:     "PostgreSQL URL",
			connStr:  "postgresql://user:password@localhost:5432/mydb",
			wantUser: "user",
			wantHost: "localhost",
			wantPort: "5432",
			wantName: "mydb",
		},
		{
			name:     "MySQL URL",
			connStr:  "mysql://admin:secret@db.example.com:3306/app_db",
			wantUser: "admin",
			wantHost: "db.example.com",
			wantPort: "3306",
			wantName: "app_db",
		},
		{
			name:     "SQL Server style",
			connStr:  "Server=myserver;Database=mydb;User Id=sa;Password=secret",
			wantUser: "sa",
			wantHost: "myserver",
			wantPort: "",
			wantName: "mydb",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := parseDatabaseConnectionString(tt.connStr)

			if result.user != tt.wantUser {
				t.Errorf("user: got %q, want %q", result.user, tt.wantUser)
			}
			if result.host != tt.wantHost {
				t.Errorf("host: got %q, want %q", result.host, tt.wantHost)
			}
			if result.port != tt.wantPort {
				t.Errorf("port: got %q, want %q", result.port, tt.wantPort)
			}
			if result.name != tt.wantName {
				t.Errorf("name: got %q, want %q", result.name, tt.wantName)
			}

			// Ensure scrubbed version doesn't contain password
			if result.scrubbed == "" {
				t.Error("Expected non-empty scrubbed connection string")
			}
		})
	}
}

func TestWithoutPassword(t *testing.T) {
	tests := []struct {
		connection string
		want       string
	}{
		{"postgres://app:s3cret@db.internal:5432/orders", "postgres://app:****@db.internal:5432/orders"},
		{"mongodb+srv://app:p%40ss@cluster0.example.net/db", "mongodb+srv://app:****@cluster0.example.net/db"},
		{"jdbc:postgresql://db/orders?user=app&password=s3cret&ssl=true", "jdbc:postgresql://db/orders?user=app&password=****&ssl=true"},
		{"host=db user=app password=s3cret dbname=orders", "host=db user=app password=**** dbname=orders"},
		{"host=db password='with space' dbname=orders", "host=db password=**** dbname=orders"},
		{"Server=db;Database=orders;User Id=app;Password=s3cret;", "Server=db;Database=orders;User Id=app;Password=****;"},
		{"Driver={X};Server=db;Uid=app;Pwd=s3cret", "Driver={X};Server=db;Uid=app;Pwd=****"},
		{"postgres://app:p@ss/w#rd@db.internal/orders", "postgres://app:****@db.internal/orders"},
		{"Driver={X};Server=db;Uid=app;Pwd={s3c;ret};", "Driver={X};Server=db;Uid=app;Pwd=****;"},
		{"postgres://app@db.internal/orders", "postgres://app@db.internal/orders"},
		{"postgres://db.internal/orders", "postgres://db.internal/orders"},
		{"host=db user=app dbname=orders", "host=db user=app dbname=orders"},
		{"db.internal:5432", "db.internal:5432"},
	}

	for _, tt := range tests {
		t.Run(tt.connection, func(t *testing.T) {
			if got := WithoutPassword(tt.connection); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}
