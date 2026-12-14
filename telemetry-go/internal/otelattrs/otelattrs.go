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
