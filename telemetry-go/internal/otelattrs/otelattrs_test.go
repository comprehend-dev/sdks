package otelattrs

import "testing"

func getter(attrs map[string]string) Getter {
	return func(key string) string { return attrs[key] }
}

func TestSystem(t *testing.T) {
	cases := []struct {
		name  string
		attrs map[string]string
		want  string
	}{
		{"older convention", map[string]string{"db.system": "postgresql"}, "postgresql"},
		{"current convention", map[string]string{"db.system.name": "postgresql"}, "postgresql"},
		{"current convention preferred", map[string]string{"db.system.name": "mysql", "db.system": "postgresql"}, "mysql"},
		{"renamed system", map[string]string{"db.system.name": "microsoft.sql_server"}, "mssql"},
		{"renamed system in both", map[string]string{"db.system.name": "oracle.db", "db.system": "oracle"}, "oracle"},
		{"absent", map[string]string{}, ""},
	}
	for _, c := range cases {
		if got := System(getter(c.attrs)); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestRenamedSystemsAreSQLWhereTheOlderNamesAre(t *testing.T) {
	for current, older := range renamedSystems {
		if IsSQL(System(getter(map[string]string{"db.system.name": current}))) != IsSQL(older) {
			t.Errorf("%s and %s disagree on whether they are SQL", current, older)
		}
	}
}

func TestIsSQL(t *testing.T) {
	for _, system := range []string{"postgresql", "mssql", "other_sql"} {
		if !IsSQL(system) {
			t.Errorf("expected %s to be SQL", system)
		}
	}
	for _, system := range []string{"mongodb", "redis", ""} {
		if IsSQL(system) {
			t.Errorf("expected %s not to be SQL", system)
		}
	}
}

func TestStatement(t *testing.T) {
	cases := []struct {
		name  string
		attrs map[string]string
		want  string
	}{
		{"older convention", map[string]string{"db.statement": "SELECT 1"}, "SELECT 1"},
		{"current convention", map[string]string{"db.query.text": "SELECT 2"}, "SELECT 2"},
		{"current convention preferred", map[string]string{"db.query.text": "SELECT 2", "db.statement": "SELECT 1"}, "SELECT 2"},
		{"absent", map[string]string{}, ""},
	}
	for _, c := range cases {
		if got := Statement(getter(c.attrs)); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestDeploymentEnvironment(t *testing.T) {
	cases := []struct {
		name  string
		attrs map[string]string
		want  string
	}{
		{"older convention", map[string]string{"deployment.environment": "prod"}, "prod"},
		{"current convention", map[string]string{"deployment.environment.name": "prod"}, "prod"},
		{"current convention preferred", map[string]string{"deployment.environment.name": "prod", "deployment.environment": "staging"}, "prod"},
		{"absent", map[string]string{}, ""},
	}
	for _, c := range cases {
		if got := DeploymentEnvironment(getter(c.attrs)); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestRenamed(t *testing.T) {
	strs := func(attrs map[string]string) Getter { return func(key string) string { return attrs[key] } }
	ints := func(attrs map[string]int64) IntGetter { return func(key string) int64 { return attrs[key] } }

	if got := HTTPRequestMethod.String(strs(map[string]string{"http.method": "GET"})); got != "GET" {
		t.Errorf("older name: got %q", got)
	}
	if got := HTTPRequestMethod.String(strs(map[string]string{"http.request.method": "POST"})); got != "POST" {
		t.Errorf("current name: got %q", got)
	}
	if got := HTTPRequestMethod.String(strs(map[string]string{"http.request.method": "POST", "http.method": "GET"})); got != "POST" {
		t.Errorf("current name preferred: got %q", got)
	}
	if got := HTTPResponseStatusCode.Int(ints(map[string]int64{"http.status_code": 404})); got != 404 {
		t.Errorf("older name: got %d", got)
	}
	if got := HTTPResponseStatusCode.Int(ints(map[string]int64{"http.response.status_code": 200, "http.status_code": 404})); got != 200 {
		t.Errorf("current name preferred: got %d", got)
	}
	if got := URLFull.String(strs(map[string]string{})); got != "" {
		t.Errorf("absent: got %q", got)
	}
}
