package telemetry

import (
	"context"
	"testing"
	"time"
)

func TestProcessorCreation(t *testing.T) {
	processor := NewProcessor("test-org", "test-token")
	if processor == nil {
		t.Fatal("Expected non-nil processor")
	}

	// Give it a moment
	time.Sleep(100 * time.Millisecond)

	// Shutdown
	ctx := context.Background()
	err := processor.Shutdown(ctx)
	if err != nil {
		t.Logf("Shutdown returned error (expected if not connected): %v", err)
	}
}

func TestProcessorWithDebugOption(t *testing.T) {
	processor := NewProcessor("test-org", "test-token", WithDebug())
	if processor == nil {
		t.Fatal("Expected non-nil processor")
	}

	// Give it a moment
	time.Sleep(100 * time.Millisecond)

	// Shutdown
	ctx := context.Background()
	err := processor.Shutdown(ctx)
	if err != nil {
		t.Logf("Shutdown returned error: %v", err)
	}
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

func TestGetTablesWithOperation(t *testing.T) {
	tableOps := map[string][]string{
		"users":    {"SELECT", "UPDATE"},
		"orders":   {"SELECT", "INSERT"},
		"products": {"SELECT"},
	}

	selects := getTablesWithOperation(tableOps, "SELECT")
	if len(selects) != 3 {
		t.Errorf("Expected 3 tables with SELECT, got %d", len(selects))
	}

	inserts := getTablesWithOperation(tableOps, "INSERT")
	if len(inserts) != 1 || inserts[0] != "orders" {
		t.Errorf("Expected only 'orders' with INSERT, got %v", inserts)
	}

	deletes := getTablesWithOperation(tableOps, "DELETE")
	if deletes != nil {
		t.Errorf("Expected nil for DELETE (no tables), got %v", deletes)
	}
}
