"""Tests for reading attributes under current and older semantic conventions."""
from comprehend_telemetry._semconv import (
    HTTP_REQUEST_METHOD,
    HTTP_RESPONSE_STATUS_CODE,
    RENAMED_DB_SYSTEMS,
    SQL_DB_SYSTEMS,
    db_statement,
    db_system,
    deployment_environment,
    renamed,
)


class TestDbSystem:
    def test_older_convention(self):
        assert db_system({'db.system': 'postgresql'}) == 'postgresql'

    def test_current_convention(self):
        assert db_system({'db.system.name': 'postgresql'}) == 'postgresql'

    def test_current_convention_preferred(self):
        assert db_system({'db.system.name': 'mysql', 'db.system': 'postgresql'}) == 'mysql'

    def test_renamed_system_given_older_name(self):
        assert db_system({'db.system.name': 'microsoft.sql_server'}) == 'mssql'
        assert db_system({'db.system.name': 'oracle.db', 'db.system': 'oracle'}) == 'oracle'

    def test_absent(self):
        assert db_system({}) is None

    def test_renamed_systems_are_sql_where_the_older_names_are(self):
        for current, older in RENAMED_DB_SYSTEMS.items():
            assert (db_system({'db.system.name': current}) in SQL_DB_SYSTEMS) == (older in SQL_DB_SYSTEMS)

    def test_other_sql_is_sql(self):
        assert db_system({'db.system.name': 'other_sql'}) in SQL_DB_SYSTEMS


class TestDbStatement:
    def test_older_convention(self):
        assert db_statement({'db.statement': 'SELECT 1'}) == 'SELECT 1'

    def test_current_convention(self):
        assert db_statement({'db.query.text': 'SELECT 2'}) == 'SELECT 2'

    def test_current_convention_preferred(self):
        assert db_statement({'db.query.text': 'SELECT 2', 'db.statement': 'SELECT 1'}) == 'SELECT 2'

    def test_absent(self):
        assert db_statement({}) is None


class TestDeploymentEnvironment:
    def test_older_convention(self):
        assert deployment_environment({'deployment.environment': 'prod'}) == 'prod'

    def test_current_convention(self):
        assert deployment_environment({'deployment.environment.name': 'prod'}) == 'prod'

    def test_current_convention_preferred(self):
        attrs = {'deployment.environment.name': 'prod', 'deployment.environment': 'staging'}
        assert deployment_environment(attrs) == 'prod'

    def test_absent_or_empty(self):
        assert deployment_environment({}) is None
        assert deployment_environment({'deployment.environment': ''}) is None



class TestRenamed:
    def test_older_name(self):
        assert renamed({'http.method': 'GET'}, HTTP_REQUEST_METHOD) == 'GET'

    def test_current_name(self):
        assert renamed({'http.request.method': 'POST'}, HTTP_REQUEST_METHOD) == 'POST'

    def test_current_name_preferred(self):
        assert renamed({'http.request.method': 'POST', 'http.method': 'GET'}, HTTP_REQUEST_METHOD) == 'POST'

    def test_keeps_the_value_type(self):
        assert renamed({'http.response.status_code': 404}, HTTP_RESPONSE_STATUS_CODE) == 404

    def test_absent_or_empty(self):
        assert renamed({}, HTTP_REQUEST_METHOD) is None
        assert renamed({'http.request.method': '', 'http.method': 'GET'}, HTTP_REQUEST_METHOD) == 'GET'
