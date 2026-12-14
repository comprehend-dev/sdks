"""Reading of span and resource attributes under both the current OpenTelemetry
semantic conventions and the older ones, which instrumentation still emits."""

from typing import Any, Mapping, NamedTuple, Optional, Set

# db.system.name values that the current conventions renamed, mapped back to
# their older db.system values. Reporting one name per database keeps its
# identity stable when an application upgrades its instrumentation.
RENAMED_DB_SYSTEMS = {
    'microsoft.sql_server': 'mssql',
    'oracle.db': 'oracle',
    'ibm.db2': 'db2',
    'ibm.informix': 'informix',
    'h2database': 'h2',
    'aws.redshift': 'redshift',
}

# SQL databases, as db_system returns them, whose queries are sent to
# comprehend.dev for analysis.
SQL_DB_SYSTEMS: Set[str] = {
    'mysql', 'postgresql', 'mssql', 'oracle', 'db2', 'sqlite', 'hsqldb', 'h2',
    'informix', 'cockroachdb', 'redshift', 'tidb', 'trino', 'greenplum', 'clickhouse',
    'other_sql',
}


def _first(attrs: Mapping[str, Any], *keys: str) -> Optional[str]:
    for key in keys:
        value = attrs.get(key)
        if value:
            return str(value)
    return None


def db_system(attrs: Mapping[str, Any]) -> Optional[str]:
    """The database system of a span, preferring db.system.name to db.system,
    with renamed systems given their older names; None if it is not a database
    operation."""
    system = _first(attrs, 'db.system.name', 'db.system')
    if system is None:
        return None
    return RENAMED_DB_SYSTEMS.get(system, system)


def db_statement(attrs: Mapping[str, Any]) -> Optional[str]:
    """The query text of a span, preferring db.query.text to db.statement."""
    return _first(attrs, 'db.query.text', 'db.statement')


def deployment_environment(attrs: Mapping[str, Any]) -> Optional[str]:
    """The deployment environment of a resource, preferring
    deployment.environment.name to deployment.environment."""
    return _first(attrs, 'deployment.environment.name', 'deployment.environment')


class Renamed(NamedTuple):
    """An attribute that the current conventions renamed: current is read first, then older,
    which instrumentation that predates the rename still emits."""
    current: str
    older: str


# HTTP attributes renamed by the stable HTTP semantic conventions.
HTTP_REQUEST_METHOD = Renamed('http.request.method', 'http.method')
HTTP_RESPONSE_STATUS_CODE = Renamed('http.response.status_code', 'http.status_code')
URL_FULL = Renamed('url.full', 'http.url')
URL_PATH = Renamed('url.path', 'http.target')
NETWORK_PROTOCOL_VERSION = Renamed('network.protocol.version', 'http.flavor')
USER_AGENT_ORIGINAL = Renamed('user_agent.original', 'http.user_agent')
HTTP_REQUEST_BODY_SIZE = Renamed('http.request.body.size', 'http.request_content_length')
HTTP_RESPONSE_BODY_SIZE = Renamed('http.response.body.size', 'http.response_content_length')


def renamed(attrs: Mapping[str, Any], attribute: Renamed) -> Any:
    """The value of a renamed attribute, preferring its current name; None if it has neither
    name (an empty string counts as absent)."""
    for key in attribute:
        value = attrs.get(key)
        if value is not None and value != '':
            return value
    return None
