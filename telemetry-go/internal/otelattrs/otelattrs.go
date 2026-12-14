// Package otelattrs reads span and resource attributes under both the current
// OpenTelemetry semantic conventions (such as db.system.name, db.query.text and
// deployment.environment.name) and the older ones (db.system, db.statement and
// deployment.environment), which instrumentation still emits.
package otelattrs

// Getter returns the string value of an attribute, or "" if it is absent.
type Getter func(key string) string

// renamedSystems maps db.system.name values that the current conventions
// renamed back to their older db.system values. Reporting one name per
// database keeps its identity stable when an application upgrades its
// instrumentation.
var renamedSystems = map[string]string{
	"microsoft.sql_server": "mssql",
	"oracle.db":            "oracle",
	"ibm.db2":              "db2",
	"ibm.informix":         "informix",
	"h2database":           "h2",
	"aws.redshift":         "redshift",
}

var sqlSystems = map[string]bool{
	"mysql": true, "postgresql": true, "mssql": true, "oracle": true,
	"db2": true, "sqlite": true, "hsqldb": true, "h2": true,
	"informix": true, "cockroachdb": true, "redshift": true,
	"tidb": true, "trino": true, "greenplum": true, "clickhouse": true,
	"other_sql": true,
}

// System returns the database system of a span, preferring db.system.name to
// db.system, with renamed systems given their older names. It returns "" for
// a span that is not a database operation.
func System(get Getter) string {
	system := get("db.system.name")
	if system == "" {
		system = get("db.system")
	}
	if older, ok := renamedSystems[system]; ok {
		return older
	}
	return system
}

// Statement returns the query text of a span, preferring db.query.text to
// db.statement.
func Statement(get Getter) string {
	if text := get("db.query.text"); text != "" {
		return text
	}
	return get("db.statement")
}

// IsSQL reports whether a system, as System returns it, is a SQL database,
// whose queries are sent to comprehend.dev for analysis.
func IsSQL(system string) bool {
	return sqlSystems[system]
}

// DeploymentEnvironment returns the deployment environment of a resource,
// preferring deployment.environment.name to deployment.environment.
func DeploymentEnvironment(get Getter) string {
	if env := get("deployment.environment.name"); env != "" {
		return env
	}
	return get("deployment.environment")
}

// Renamed is an attribute that the current conventions renamed: Current is
// read first, then Older, which instrumentation that predates the rename
// still emits.
type Renamed struct {
	Current, Older string
}

// HTTP attributes renamed by the stable HTTP semantic conventions.
var (
	HTTPRequestMethod      = Renamed{"http.request.method", "http.method"}
	HTTPResponseStatusCode = Renamed{"http.response.status_code", "http.status_code"}
	URLFull                = Renamed{"url.full", "http.url"}
	URLPath                = Renamed{"url.path", "http.target"}
	NetworkProtocolVersion = Renamed{"network.protocol.version", "http.flavor"}
	UserAgentOriginal      = Renamed{"user_agent.original", "http.user_agent"}
	HTTPRequestBodySize    = Renamed{"http.request.body.size", "http.request_content_length"}
	HTTPResponseBodySize   = Renamed{"http.response.body.size", "http.response_content_length"}
)

// IntGetter returns the integer value of an attribute, or 0 if it is absent.
type IntGetter func(key string) int64

// String returns the attribute's string value, preferring the current name.
func (r Renamed) String(get Getter) string {
	if value := get(r.Current); value != "" {
		return value
	}
	return get(r.Older)
}

// Int returns the attribute's integer value, preferring the current name.
func (r Renamed) Int(get IntGetter) int64 {
	if value := get(r.Current); value != 0 {
		return value
	}
	return get(r.Older)
}
