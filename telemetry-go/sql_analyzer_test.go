package telemetry

import (
	"fmt"
	"strings"
	"testing"
)

// Helper function to check if a slice contains a specific string
func contains(slice []string, str string) bool {
	for _, s := range slice {
		if s == str {
			return true
		}
	}
	return false
}

// Helper function to check if two string slices have the same elements (order doesn't matter)
func sameElements(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	counts := make(map[string]int)
	for _, s := range a {
		counts[s]++
	}
	for _, s := range b {
		counts[s]--
		if counts[s] < 0 {
			return false
		}
	}
	return true
}

func TestDetectsSimpleSelectFromOneTable(t *testing.T) {
	sql := "SELECT * FROM users"
	result := AnalyzeSQL(sql)

	if len(result.TableOperations) != 1 {
		t.Errorf("Expected 1 table, got %d", len(result.TableOperations))
	}
	if ops, ok := result.TableOperations["users"]; !ok || !contains(ops, "SELECT") {
		t.Errorf("Expected users table with SELECT operation, got %v", result.TableOperations)
	}
	if result.PresentableQuery != sql {
		t.Errorf("Expected presentable query to be %q, got %q", sql, result.PresentableQuery)
	}
}

func TestDetectsInsertIntoValues(t *testing.T) {
	sql := "INSERT INTO logs (message, level) VALUES ('hi', 'info')"
	result := AnalyzeSQL(sql)

	if ops, ok := result.TableOperations["logs"]; !ok || !contains(ops, "INSERT") {
		t.Errorf("Expected logs table with INSERT operation, got %v", result.TableOperations)
	}
	expected := "INSERT INTO logs (message, level) VALUES (...)"
	if result.PresentableQuery != expected {
		t.Errorf("Expected presentable query to be %q, got %q", expected, result.PresentableQuery)
	}
}

func TestDetectsInsertIntoSelect(t *testing.T) {
	sql := "INSERT INTO archive SELECT * FROM logs"
	result := AnalyzeSQL(sql)

	if len(result.TableOperations) != 2 {
		t.Errorf("Expected 2 tables, got %d", len(result.TableOperations))
	}
	if ops, ok := result.TableOperations["archive"]; !ok || !contains(ops, "INSERT") {
		t.Errorf("Expected archive table with INSERT operation")
	}
	if ops, ok := result.TableOperations["logs"]; !ok || !contains(ops, "SELECT") {
		t.Errorf("Expected logs table with SELECT operation")
	}
	if result.PresentableQuery != sql {
		t.Errorf("Expected presentable query to be %q, got %q", sql, result.PresentableQuery)
	}
}

func TestDetectsSimpleUpdate(t *testing.T) {
	sql := "UPDATE users SET last_login = NOW() WHERE id = 1"
	result := AnalyzeSQL(sql)

	if ops, ok := result.TableOperations["users"]; !ok || !contains(ops, "UPDATE") {
		t.Errorf("Expected users table with UPDATE operation, got %v", result.TableOperations)
	}
	if result.PresentableQuery != sql {
		t.Errorf("Expected presentable query to match input")
	}
}

func TestDetectsSimpleDelete(t *testing.T) {
	sql := "DELETE FROM sessions WHERE expired = true"
	result := AnalyzeSQL(sql)

	if ops, ok := result.TableOperations["sessions"]; !ok || !contains(ops, "DELETE") {
		t.Errorf("Expected sessions table with DELETE operation, got %v", result.TableOperations)
	}
	if result.PresentableQuery != sql {
		t.Errorf("Expected presentable query to match input")
	}
}

func TestDetectsTablesInDeleteUsingClause(t *testing.T) {
	sql := `
            DELETE FROM sessions
            USING users
            WHERE sessions.user_id = users.id
          `
	result := AnalyzeSQL(sql)

	if len(result.TableOperations) != 2 {
		t.Errorf("Expected 2 tables, got %d", len(result.TableOperations))
	}
	if ops, ok := result.TableOperations["sessions"]; !ok || !contains(ops, "DELETE") {
		t.Errorf("Expected sessions table with DELETE operation")
	}
	if ops, ok := result.TableOperations["users"]; !ok || !contains(ops, "SELECT") {
		t.Errorf("Expected users table with SELECT operation")
	}

	normalizedLower := strings.ToLower(result.NormalizedQuery)
	if !strings.Contains(normalizedLower, "delete") {
		t.Errorf("Expected normalized query to contain 'delete'")
	}
	if !strings.Contains(normalizedLower, "sessions") {
		t.Errorf("Expected normalized query to contain 'sessions'")
	}
	if !strings.Contains(normalizedLower, "using") {
		t.Errorf("Expected normalized query to contain 'using'")
	}
	if !strings.Contains(normalizedLower, "users") {
		t.Errorf("Expected normalized query to contain 'users'")
	}
}

func TestDetectsTablesWithAliasesInFromClause(t *testing.T) {
	sql := `
            SELECT u.id, u.name
            FROM users u
            WHERE u.active = true
          `
	result := AnalyzeSQL(sql)

	if len(result.TableOperations) != 1 {
		t.Errorf("Expected 1 table, got %d", len(result.TableOperations))
	}
	if ops, ok := result.TableOperations["users"]; !ok || !contains(ops, "SELECT") {
		t.Errorf("Expected users table with SELECT operation")
	}

	normalizedLower := strings.ToLower(result.NormalizedQuery)
	if !strings.Contains(normalizedLower, "from") {
		t.Errorf("Expected normalized query to contain 'from'")
	}
	if !strings.Contains(normalizedLower, "users") {
		t.Errorf("Expected normalized query to contain 'users'")
	}
}

func TestHandlesMultipleOperationsOnSameTable(t *testing.T) {
	sql := `
          INSERT INTO stats (user_id, value)
          SELECT id, 42 FROM users;
          UPDATE stats SET value = 99 WHERE value < 50;
        `
	result := AnalyzeSQL(sql)

	if len(result.TableOperations) != 2 {
		t.Errorf("Expected 2 tables, got %d", len(result.TableOperations))
	}
	if ops, ok := result.TableOperations["stats"]; !ok || !sameElements(ops, []string{"INSERT", "UPDATE"}) {
		t.Errorf("Expected stats table with INSERT and UPDATE operations, got %v", ops)
	}
	if ops, ok := result.TableOperations["users"]; !ok || !contains(ops, "SELECT") {
		t.Errorf("Expected users table with SELECT operation")
	}
}

func TestDetectsTablesInReplaceIntoStatements(t *testing.T) {
	sql := `
            REPLACE INTO users (id, name) VALUES (1, 'Alice');
          `
	result := AnalyzeSQL(sql)

	if ops, ok := result.TableOperations["users"]; !ok {
		t.Errorf("Expected users table")
	} else if !sameElements(ops, []string{"INSERT", "UPDATE"}) {
		t.Errorf("Expected INSERT and UPDATE operations, got %v", ops)
	}

	normalizedLower := strings.ToLower(result.NormalizedQuery)
	if !strings.Contains(normalizedLower, "replace") {
		t.Errorf("Expected normalized query to contain 'replace'")
	}
	if !strings.Contains(normalizedLower, "users") {
		t.Errorf("Expected normalized query to contain 'users'")
	}

	expected := `
            REPLACE INTO users (id, name) VALUES (...);
          `
	if result.PresentableQuery != expected {
		t.Errorf("Expected presentable query to be %q, got %q", expected, result.PresentableQuery)
	}
}

func TestDetectsOperationTypeFromMergeWhenClause(t *testing.T) {
	sql := `
            MERGE INTO inventory AS t
            USING incoming AS s
            ON t.sku = s.sku
            WHEN MATCHED THEN
              UPDATE SET t.qty = t.qty + s.qty
            WHEN NOT MATCHED THEN
              INSERT (sku, qty) VALUES (s.sku, s.qty);
          `
	result := AnalyzeSQL(sql)

	if len(result.TableOperations) != 2 {
		t.Errorf("Expected 2 tables, got %d", len(result.TableOperations))
	}
	if ops, ok := result.TableOperations["inventory"]; !ok || !sameElements(ops, []string{"INSERT", "UPDATE"}) {
		t.Errorf("Expected inventory table with INSERT and UPDATE operations, got %v", ops)
	}
	if ops, ok := result.TableOperations["incoming"]; !ok || !contains(ops, "SELECT") {
		t.Errorf("Expected incoming table with SELECT operation")
	}

	normalizedLower := strings.ToLower(result.NormalizedQuery)
	if !strings.Contains(normalizedLower, "merge") {
		t.Errorf("Expected normalized query to contain 'merge'")
	}
	if !strings.Contains(normalizedLower, "inventory") {
		t.Errorf("Expected normalized query to contain 'inventory'")
	}

	expected := `
            MERGE INTO inventory AS t
            USING incoming AS s
            ON t.sku = s.sku
            WHEN MATCHED THEN
              UPDATE SET t.qty = t.qty + s.qty
            WHEN NOT MATCHED THEN
              INSERT (sku, qty) VALUES (...);
          `
	if result.PresentableQuery != expected {
		t.Errorf("Expected presentable query with collapsed VALUES")
	}
}

func TestHandlesDoubleQuotedIdentifiers(t *testing.T) {
	sql := `SELECT * FROM "Users" WHERE "Users"."Id" = 42`
	result := AnalyzeSQL(sql)

	if ops, ok := result.TableOperations["users"]; !ok || !contains(ops, "SELECT") {
		t.Errorf("Expected users table with SELECT operation, got %v", result.TableOperations)
	}

	normalizedLower := strings.ToLower(result.NormalizedQuery)
	if !strings.Contains(normalizedLower, "users") {
		t.Errorf("Expected normalized query to contain 'users'")
	}
	if result.PresentableQuery != sql {
		t.Errorf("Expected presentable query to match input")
	}
}

func TestHandlesBacktickQuotedIdentifiers(t *testing.T) {
	sql := "SELECT * FROM `auditLogs` WHERE `eventType` = \"login\""
	result := AnalyzeSQL(sql)

	if ops, ok := result.TableOperations["auditlogs"]; !ok || !contains(ops, "SELECT") {
		t.Errorf("Expected auditlogs table with SELECT operation, got %v", result.TableOperations)
	}

	normalizedLower := strings.ToLower(result.NormalizedQuery)
	if !strings.Contains(normalizedLower, "auditlogs") {
		t.Errorf("Expected normalized query to contain 'auditlogs'")
	}
	if result.PresentableQuery != sql {
		t.Errorf("Expected presentable query to match input")
	}
}

func TestHandlesBracketQuotedIdentifiers(t *testing.T) {
	sql := "SELECT [userId], [userName] FROM [Accounts]"
	result := AnalyzeSQL(sql)

	if ops, ok := result.TableOperations["accounts"]; !ok || !contains(ops, "SELECT") {
		t.Errorf("Expected accounts table with SELECT operation, got %v", result.TableOperations)
	}

	normalizedLower := strings.ToLower(result.NormalizedQuery)
	if !strings.Contains(normalizedLower, "accounts") {
		t.Errorf("Expected normalized query to contain 'accounts'")
	}
	if result.PresentableQuery != sql {
		t.Errorf("Expected presentable query to match input")
	}
}

func TestNormalizesQuotedTableNamesAndColumnsToLowercase(t *testing.T) {
	sql := `SELECT "ID", "Email" FROM "Customer"`
	result := AnalyzeSQL(sql)

	if ops, ok := result.TableOperations["customer"]; !ok || !contains(ops, "SELECT") {
		t.Errorf("Expected customer table with SELECT operation, got %v", result.TableOperations)
	}

	normalizedLower := strings.ToLower(result.NormalizedQuery)
	if !strings.Contains(normalizedLower, "customer") {
		t.Errorf("Expected normalized query to contain 'customer'")
	}
	if result.PresentableQuery != sql {
		t.Errorf("Expected presentable query to match input")
	}
}

func TestDetectsRealTablesFromSubqueriesInFromClause(t *testing.T) {
	sql := `
            SELECT sq.name
            FROM (
              SELECT name FROM employees WHERE active = true
            ) sq
          `
	result := AnalyzeSQL(sql)

	if len(result.TableOperations) != 1 {
		t.Errorf("Expected 1 table, got %d", len(result.TableOperations))
	}
	if ops, ok := result.TableOperations["employees"]; !ok || !contains(ops, "SELECT") {
		t.Errorf("Expected employees table with SELECT operation")
	}

	normalizedLower := strings.ToLower(result.NormalizedQuery)
	if !strings.Contains(normalizedLower, "employees") {
		t.Errorf("Expected normalized query to contain 'employees'")
	}
}

func TestDoesNotTreatFromFunctionAsTable(t *testing.T) {
	sql := `
            SELECT * FROM get_active_users();
          `
	result := AnalyzeSQL(sql)

	if len(result.TableOperations) != 0 {
		t.Errorf("Expected 0 tables, got %d: %v", len(result.TableOperations), result.TableOperations)
	}

	normalizedLower := strings.ToLower(result.NormalizedQuery)
	if !strings.Contains(normalizedLower, "get_active_users") {
		t.Errorf("Expected normalized query to contain 'get_active_users'")
	}
}

func TestDetectsSimpleInnerJoin(t *testing.T) {
	sql := `
          SELECT * FROM users
          JOIN orders ON users.id = orders.user_id
        `
	result := AnalyzeSQL(sql)

	if len(result.TableOperations) != 2 {
		t.Errorf("Expected 2 tables, got %d", len(result.TableOperations))
	}
	if ops, ok := result.TableOperations["users"]; !ok || !contains(ops, "SELECT") {
		t.Errorf("Expected users table with SELECT operation")
	}
	if ops, ok := result.TableOperations["orders"]; !ok || !contains(ops, "SELECT") {
		t.Errorf("Expected orders table with SELECT operation")
	}
}

func TestDetectsLeftJoin(t *testing.T) {
	sql := `
          SELECT u.name, o.total
          FROM users u
          LEFT JOIN orders o ON u.id = o.user_id
        `
	result := AnalyzeSQL(sql)

	if len(result.TableOperations) != 2 {
		t.Errorf("Expected 2 tables, got %d", len(result.TableOperations))
	}
	if ops, ok := result.TableOperations["users"]; !ok || !contains(ops, "SELECT") {
		t.Errorf("Expected users table with SELECT operation")
	}
	if ops, ok := result.TableOperations["orders"]; !ok || !contains(ops, "SELECT") {
		t.Errorf("Expected orders table with SELECT operation")
	}
}

func TestDetectsRightJoin(t *testing.T) {
	sql := `
          SELECT * FROM payments
          RIGHT JOIN invoices ON payments.invoice_id = invoices.id
        `
	result := AnalyzeSQL(sql)

	if len(result.TableOperations) != 2 {
		t.Errorf("Expected 2 tables, got %d", len(result.TableOperations))
	}
	if ops, ok := result.TableOperations["payments"]; !ok || !contains(ops, "SELECT") {
		t.Errorf("Expected payments table with SELECT operation")
	}
	if ops, ok := result.TableOperations["invoices"]; !ok || !contains(ops, "SELECT") {
		t.Errorf("Expected invoices table with SELECT operation")
	}
}

func TestDetectsFullOuterJoin(t *testing.T) {
	sql := `
          SELECT * FROM logs l
          FULL OUTER JOIN metrics m ON l.time = m.time
        `
	result := AnalyzeSQL(sql)

	if len(result.TableOperations) != 2 {
		t.Errorf("Expected 2 tables, got %d", len(result.TableOperations))
	}
	if ops, ok := result.TableOperations["logs"]; !ok || !contains(ops, "SELECT") {
		t.Errorf("Expected logs table with SELECT operation")
	}
	if ops, ok := result.TableOperations["metrics"]; !ok || !contains(ops, "SELECT") {
		t.Errorf("Expected metrics table with SELECT operation")
	}
}

func TestDetectsJoinWithSubqueryAlias(t *testing.T) {
	sql := `
          SELECT * FROM users u
          JOIN (SELECT * FROM events WHERE type = 'login') e ON u.id = e.user_id
        `
	result := AnalyzeSQL(sql)

	if len(result.TableOperations) != 2 {
		t.Errorf("Expected 2 tables, got %d", len(result.TableOperations))
	}
	if ops, ok := result.TableOperations["users"]; !ok || !contains(ops, "SELECT") {
		t.Errorf("Expected users table with SELECT operation")
	}
	if ops, ok := result.TableOperations["events"]; !ok || !contains(ops, "SELECT") {
		t.Errorf("Expected events table with SELECT operation")
	}
}

func TestIgnoresSubqueryAliasAfterJoin(t *testing.T) {
	sql := `
          SELECT * FROM users
          JOIN (SELECT * FROM sessions) AS s ON users.id = s.user_id
        `
	result := AnalyzeSQL(sql)

	if len(result.TableOperations) != 2 {
		t.Errorf("Expected 2 tables, got %d", len(result.TableOperations))
	}
	if ops, ok := result.TableOperations["users"]; !ok || !contains(ops, "SELECT") {
		t.Errorf("Expected users table with SELECT operation")
	}
	if ops, ok := result.TableOperations["sessions"]; !ok || !contains(ops, "SELECT") {
		t.Errorf("Expected sessions table with SELECT operation")
	}
}

func TestHandlesJoinWithQuotedIdentifiers(t *testing.T) {
	sql := `
          SELECT * FROM "userData"
          JOIN "auditLogs" ON "userData"."id" = "auditLogs"."userId"
        `
	result := AnalyzeSQL(sql)

	if len(result.TableOperations) != 2 {
		t.Errorf("Expected 2 tables, got %d", len(result.TableOperations))
	}
	if ops, ok := result.TableOperations["userdata"]; !ok || !contains(ops, "SELECT") {
		t.Errorf("Expected userdata table with SELECT operation")
	}
	if ops, ok := result.TableOperations["auditlogs"]; !ok || !contains(ops, "SELECT") {
		t.Errorf("Expected auditlogs table with SELECT operation")
	}
}

func TestDetectsTablesInvolvedInLateralJoins(t *testing.T) {
	sql := `
            SELECT u.id, r.*
            FROM users u
            LEFT JOIN LATERAL (
              SELECT * FROM reports WHERE reports.user_id = u.id ORDER BY created_at DESC LIMIT 1
            ) r ON true
          `
	result := AnalyzeSQL(sql)

	if len(result.TableOperations) != 2 {
		t.Errorf("Expected 2 tables, got %d", len(result.TableOperations))
	}
	if ops, ok := result.TableOperations["users"]; !ok || !contains(ops, "SELECT") {
		t.Errorf("Expected users table with SELECT operation")
	}
	if ops, ok := result.TableOperations["reports"]; !ok || !contains(ops, "SELECT") {
		t.Errorf("Expected reports table with SELECT operation")
	}

	normalizedLower := strings.ToLower(result.NormalizedQuery)
	if !strings.Contains(normalizedLower, "lateral") {
		t.Errorf("Expected normalized query to contain 'lateral'")
	}
	if !strings.Contains(normalizedLower, "reports") {
		t.Errorf("Expected normalized query to contain 'reports'")
	}
}

func TestCollapsesInClausesWithValuesToAvoidCardinalityExplosion(t *testing.T) {
	sql := "SELECT name FROM users WHERE id IN (1, 2, 3)"
	result := AnalyzeSQL(sql)

	if ops, ok := result.TableOperations["users"]; !ok || !contains(ops, "SELECT") {
		t.Errorf("Expected users table with SELECT operation")
	}
	if !strings.Contains(result.NormalizedQuery, "IN(...)") {
		t.Errorf("Expected normalized query to contain 'IN(...)', got %q", result.NormalizedQuery)
	}
	expected := "SELECT name FROM users WHERE id IN (...)"
	if result.PresentableQuery != expected {
		t.Errorf("Expected presentable query to be %q, got %q", expected, result.PresentableQuery)
	}
}

func TestPreservesAndAnalyzesSubqueryInInClause(t *testing.T) {
	sql := "SELECT * FROM users WHERE id IN (SELECT user_id FROM events)"
	result := AnalyzeSQL(sql)

	if len(result.TableOperations) != 2 {
		t.Errorf("Expected 2 tables, got %d", len(result.TableOperations))
	}
	if ops, ok := result.TableOperations["users"]; !ok || !contains(ops, "SELECT") {
		t.Errorf("Expected users table with SELECT operation")
	}
	if ops, ok := result.TableOperations["events"]; !ok || !contains(ops, "SELECT") {
		t.Errorf("Expected events table with SELECT operation")
	}
	if !strings.Contains(result.NormalizedQuery, "IN") {
		t.Errorf("Expected normalized query to contain 'IN'")
	}
	if !strings.Contains(result.NormalizedQuery, "SELECT") {
		t.Errorf("Expected normalized query to contain 'SELECT'")
	}
	if result.PresentableQuery != sql {
		t.Errorf("Expected presentable query to match input")
	}
}

func TestIgnoresCTEsInTableDetection(t *testing.T) {
	sql := `
          WITH recent_orders AS (
            SELECT * FROM orders
          )
          SELECT * FROM recent_orders JOIN users ON users.id = recent_orders.user_id
        `
	result := AnalyzeSQL(sql)

	if _, ok := result.TableOperations["recent_orders"]; ok {
		t.Errorf("Should not include CTE 'recent_orders' as a table")
	}
	if len(result.TableOperations) != 2 {
		t.Errorf("Expected 2 tables, got %d", len(result.TableOperations))
	}
	if ops, ok := result.TableOperations["orders"]; !ok || !contains(ops, "SELECT") {
		t.Errorf("Expected orders table with SELECT operation")
	}
	if ops, ok := result.TableOperations["users"]; !ok || !contains(ops, "SELECT") {
		t.Errorf("Expected users table with SELECT operation")
	}
}

func TestHandlesMultipleCTEsAndIgnoresThemAsTables(t *testing.T) {
	sql := `
            WITH active_users AS (
              SELECT * FROM users WHERE active = true
            ),
            recent_logins AS (
              SELECT * FROM logins WHERE login_time > NOW() - INTERVAL '7 days'
            )
            SELECT au.id, rl.login_time
            FROM active_users au
            JOIN recent_logins rl ON au.id = rl.user_id
            JOIN sessions s ON s.user_id = au.id
          `
	result := AnalyzeSQL(sql)

	if len(result.TableOperations) != 3 {
		t.Errorf("Expected 3 tables, got %d: %v", len(result.TableOperations), result.TableOperations)
	}
	if ops, ok := result.TableOperations["users"]; !ok || !contains(ops, "SELECT") {
		t.Errorf("Expected users table with SELECT operation")
	}
	if ops, ok := result.TableOperations["logins"]; !ok || !contains(ops, "SELECT") {
		t.Errorf("Expected logins table with SELECT operation")
	}
	if ops, ok := result.TableOperations["sessions"]; !ok || !contains(ops, "SELECT") {
		t.Errorf("Expected sessions table with SELECT operation")
	}

	if _, ok := result.TableOperations["active_users"]; ok {
		t.Errorf("Should not include CTE 'active_users' as a table")
	}
	if _, ok := result.TableOperations["recent_logins"]; ok {
		t.Errorf("Should not include CTE 'recent_logins' as a table")
	}

	// Check that CTEs are preserved in normalized query
	normalizedLower := strings.ToLower(result.NormalizedQuery)
	if !strings.Contains(normalizedLower, "active_users") {
		t.Errorf("Expected normalized query to contain 'active_users'")
	}
	if !strings.Contains(normalizedLower, "recent_logins") {
		t.Errorf("Expected normalized query to contain 'recent_logins'")
	}
}

func TestHandlesMultipleQuotedCTEsAndRealQuotedTableNames(t *testing.T) {
	sql := `
            WITH "ActiveUsers" AS (
              SELECT * FROM "Users" WHERE "Active" = true
            ),
            [RecentLogins] AS (
              SELECT * FROM [Logins] WHERE [LoginTime] > NOW() - INTERVAL '7 days'
            )
            SELECT au."Id", rl."LoginTime"
            FROM "ActiveUsers" au
            JOIN [RecentLogins] rl ON au."Id" = rl."UserId"
            JOIN ` + "`Sessions`" + ` s ON s.` + "`UserId`" + ` = au."Id"
          `
	result := AnalyzeSQL(sql)

	if len(result.TableOperations) != 3 {
		t.Errorf("Expected 3 tables, got %d: %v", len(result.TableOperations), result.TableOperations)
	}
	if ops, ok := result.TableOperations["users"]; !ok || !contains(ops, "SELECT") {
		t.Errorf("Expected users table with SELECT operation")
	}
	if ops, ok := result.TableOperations["logins"]; !ok || !contains(ops, "SELECT") {
		t.Errorf("Expected logins table with SELECT operation")
	}
	if ops, ok := result.TableOperations["sessions"]; !ok || !contains(ops, "SELECT") {
		t.Errorf("Expected sessions table with SELECT operation")
	}

	if _, ok := result.TableOperations["activeusers"]; ok {
		t.Errorf("Should not include CTE 'activeusers' as a table")
	}
	if _, ok := result.TableOperations["recentlogins"]; ok {
		t.Errorf("Should not include CTE 'recentlogins' as a table")
	}

	normalizedLower := strings.ToLower(result.NormalizedQuery)
	if !strings.Contains(normalizedLower, "activeusers") {
		t.Errorf("Expected normalized query to contain 'activeusers'")
	}
	if !strings.Contains(normalizedLower, "recentlogins") {
		t.Errorf("Expected normalized query to contain 'recentlogins'")
	}
	if !strings.Contains(normalizedLower, "sessions") {
		t.Errorf("Expected normalized query to contain 'sessions'")
	}
}

func TestHandlesRecursiveCTEsAndIgnoresCTEAliasAsTable(t *testing.T) {
	sql := `
            WITH RECURSIVE descendants AS (
              SELECT id, parent_id FROM categories WHERE parent_id IS NULL
              UNION ALL
              SELECT c.id, c.parent_id
              FROM categories c
              JOIN descendants d ON c.parent_id = d.id
            )
            SELECT * FROM descendants;
          `
	result := AnalyzeSQL(sql)

	if len(result.TableOperations) != 1 {
		t.Errorf("Expected 1 table, got %d: %v", len(result.TableOperations), result.TableOperations)
	}
	if ops, ok := result.TableOperations["categories"]; !ok || !contains(ops, "SELECT") {
		t.Errorf("Expected categories table with SELECT operation")
	}

	if _, ok := result.TableOperations["descendants"]; ok {
		t.Errorf("Should not include CTE 'descendants' as a table")
	}

	normalizedLower := strings.ToLower(result.NormalizedQuery)
	if !strings.Contains(normalizedLower, "recursive") {
		t.Errorf("Expected normalized query to contain 'recursive'")
	}
	if !strings.Contains(normalizedLower, "descendants") {
		t.Errorf("Expected normalized query to contain 'descendants'")
	}
}

func TestIgnoresFunctionArgumentInExtractWhenDetectingTables(t *testing.T) {
	sql := `
          SELECT id, extract('epoch' FROM created) AS time, actor, changes
          FROM transactions
          WHERE transactions.id = $1
        `
	result := AnalyzeSQL(sql)

	if len(result.TableOperations) != 1 {
		t.Errorf("Expected 1 table, got %d: %v", len(result.TableOperations), result.TableOperations)
	}
	if ops, ok := result.TableOperations["transactions"]; !ok || !contains(ops, "SELECT") {
		t.Errorf("Expected transactions table with SELECT operation")
	}

	normalizedLower := strings.ToLower(result.NormalizedQuery)
	if !strings.Contains(normalizedLower, "extract") {
		t.Errorf("Expected normalized query to contain 'extract'")
	}
	if !strings.Contains(normalizedLower, "created") {
		t.Errorf("Expected normalized query to contain 'created'")
	}
}

// Bulk INSERT VALUES tests

func TestCollapsesSingleValuesTupleToMaintainConsistency(t *testing.T) {
	sql := "INSERT INTO users (name, email) VALUES ('Alice', 'alice@example.com')"
	result := AnalyzeSQL(sql)

	if ops, ok := result.TableOperations["users"]; !ok || !contains(ops, "INSERT") {
		t.Errorf("Expected users table with INSERT operation")
	}
	if !strings.Contains(result.NormalizedQuery, "VALUES(...)") {
		t.Errorf("Expected normalized query to contain 'VALUES(...)', got %q", result.NormalizedQuery)
	}
	expected := "INSERT INTO users (name, email) VALUES (...)"
	if result.PresentableQuery != expected {
		t.Errorf("Expected presentable query to be %q, got %q", expected, result.PresentableQuery)
	}
}

func TestCollapsesMultipleValuesTuplesToReduceCardinality(t *testing.T) {
	sql := "INSERT INTO users (name, email) VALUES ('Alice', 'alice@example.com'), ('Bob', 'bob@example.com'), ('Charlie', 'charlie@example.com')"
	result := AnalyzeSQL(sql)

	if ops, ok := result.TableOperations["users"]; !ok || !contains(ops, "INSERT") {
		t.Errorf("Expected users table with INSERT operation")
	}
	if !strings.Contains(result.NormalizedQuery, "VALUES(...)") {
		t.Errorf("Expected normalized query to contain 'VALUES(...)', got %q", result.NormalizedQuery)
	}
	expected := "INSERT INTO users (name, email) VALUES (...)"
	if result.PresentableQuery != expected {
		t.Errorf("Expected presentable query to be %q, got %q", expected, result.PresentableQuery)
	}
}

func TestCollapsesMultiLineBulkInsertValues(t *testing.T) {
	sql := `INSERT INTO products (name, price, category_id) VALUES
            ('Laptop', 999.99, 1),
            ('Mouse', 29.99, 2),
            ('Keyboard', 79.99, 2),
            ('Monitor', 299.99, 3)`
	result := AnalyzeSQL(sql)

	if ops, ok := result.TableOperations["products"]; !ok || !contains(ops, "INSERT") {
		t.Errorf("Expected products table with INSERT operation")
	}
	if !strings.Contains(result.NormalizedQuery, "VALUES(...)") {
		t.Errorf("Expected normalized query to contain 'VALUES(...)'")
	}
	expected := `INSERT INTO products (name, price, category_id) VALUES
            (...)`
	if result.PresentableQuery != expected {
		t.Errorf("Expected presentable query with collapsed VALUES")
	}
}

func TestHandlesBulkInsertWithDifferentSpacingAndFormatting(t *testing.T) {
	sql := "INSERT INTO logs(timestamp,level,message)VALUES('2023-01-01','info','start'),('2023-01-02','error','failed'),('2023-01-03','info','end')"
	result := AnalyzeSQL(sql)

	if ops, ok := result.TableOperations["logs"]; !ok || !contains(ops, "INSERT") {
		t.Errorf("Expected logs table with INSERT operation")
	}
	if !strings.Contains(result.NormalizedQuery, "VALUES(...)") {
		t.Errorf("Expected normalized query to contain 'VALUES(...)'")
	}
	expected := "INSERT INTO logs(timestamp,level,message)VALUES(...)"
	if result.PresentableQuery != expected {
		t.Errorf("Expected presentable query to be %q, got %q", expected, result.PresentableQuery)
	}
}

func TestCollapsesReplaceIntoWithMultipleValuesTuples(t *testing.T) {
	sql := "REPLACE INTO cache (key, value, expires) VALUES ('user:1', 'data1', 3600), ('user:2', 'data2', 3600)"
	result := AnalyzeSQL(sql)

	if ops, ok := result.TableOperations["cache"]; !ok {
		t.Errorf("Expected cache table")
	} else if !sameElements(ops, []string{"INSERT", "UPDATE"}) {
		t.Errorf("Expected INSERT and UPDATE operations, got %v", ops)
	}
	if !strings.Contains(result.NormalizedQuery, "VALUES(...)") {
		t.Errorf("Expected normalized query to contain 'VALUES(...)'")
	}
	expected := "REPLACE INTO cache (key, value, expires) VALUES (...)"
	if result.PresentableQuery != expected {
		t.Errorf("Expected presentable query to be %q, got %q", expected, result.PresentableQuery)
	}
}

func TestHandlesBulkInsertWithComplexNestedValues(t *testing.T) {
	sql := `INSERT INTO events (data, metadata) VALUES
            ('{"type":"login"}', '{"source":"web","ip":"192.168.1.1"}'),
            ('{"type":"logout"}', '{"source":"mobile","ip":"10.0.0.1"}')`
	result := AnalyzeSQL(sql)

	if ops, ok := result.TableOperations["events"]; !ok || !contains(ops, "INSERT") {
		t.Errorf("Expected events table with INSERT operation")
	}
	if !strings.Contains(result.NormalizedQuery, "VALUES(...)") {
		t.Errorf("Expected normalized query to contain 'VALUES(...)'")
	}
	expected := `INSERT INTO events (data, metadata) VALUES
            (...)`
	if result.PresentableQuery != expected {
		t.Errorf("Expected presentable query with collapsed VALUES")
	}
}

func TestPreservesInsertWithSubqueryNotValues(t *testing.T) {
	sql := "INSERT INTO archive SELECT * FROM logs WHERE created < '2023-01-01'"
	result := AnalyzeSQL(sql)

	if len(result.TableOperations) != 2 {
		t.Errorf("Expected 2 tables, got %d", len(result.TableOperations))
	}
	if ops, ok := result.TableOperations["archive"]; !ok || !contains(ops, "INSERT") {
		t.Errorf("Expected archive table with INSERT operation")
	}
	if ops, ok := result.TableOperations["logs"]; !ok || !contains(ops, "SELECT") {
		t.Errorf("Expected logs table with SELECT operation")
	}
	if result.PresentableQuery != sql {
		t.Errorf("Expected presentable query to match input")
	}
	if strings.Contains(result.NormalizedQuery, "VALUES(...)") {
		t.Errorf("Should not contain 'VALUES(...)' for INSERT...SELECT")
	}
}

func TestHandlesBulkInsertWithQuotedIdentifiers(t *testing.T) {
	sql := `INSERT INTO "UserProfiles" ("firstName", "lastName") VALUES ('John', 'Doe'), ('Jane', 'Smith')`
	result := AnalyzeSQL(sql)

	if ops, ok := result.TableOperations["userprofiles"]; !ok || !contains(ops, "INSERT") {
		t.Errorf("Expected userprofiles table with INSERT operation")
	}
	if !strings.Contains(result.NormalizedQuery, "VALUES(...)") {
		t.Errorf("Expected normalized query to contain 'VALUES(...)'")
	}
	expected := `INSERT INTO "UserProfiles" ("firstName", "lastName") VALUES (...)`
	if result.PresentableQuery != expected {
		t.Errorf("Expected presentable query to be %q, got %q", expected, result.PresentableQuery)
	}
}

func TestHandlesBulkInsertWithMixedValueTypesIncludingNull(t *testing.T) {
	sql := `INSERT INTO metrics (name, value, tags) VALUES
            ('cpu_usage', 85.5, NULL),
            ('memory_usage', 67.2, 'production'),
            ('disk_usage', NULL, 'staging')`
	result := AnalyzeSQL(sql)

	if ops, ok := result.TableOperations["metrics"]; !ok || !contains(ops, "INSERT") {
		t.Errorf("Expected metrics table with INSERT operation")
	}
	if !strings.Contains(result.NormalizedQuery, "VALUES(...)") {
		t.Errorf("Expected normalized query to contain 'VALUES(...)'")
	}
	expected := `INSERT INTO metrics (name, value, tags) VALUES
            (...)`
	if result.PresentableQuery != expected {
		t.Errorf("Expected presentable query with collapsed VALUES")
	}
}

func TestHandlesVeryLargeBulkInsertCardinalityExplosionScenario(t *testing.T) {
	// Generate a bulk insert with many VALUES tuples to simulate real cardinality issues
	valueTuples := []string{}
	for i := 0; i < 100; i++ {
		valueTuples = append(valueTuples, fmt.Sprintf("('user%d', 'user%d@example.com')", i, i))
	}
	sql := fmt.Sprintf("INSERT INTO users (name, email) VALUES %s", strings.Join(valueTuples, ", "))
	result := AnalyzeSQL(sql)

	if ops, ok := result.TableOperations["users"]; !ok || !contains(ops, "INSERT") {
		t.Errorf("Expected users table with INSERT operation")
	}
	if !strings.Contains(result.NormalizedQuery, "VALUES(...)") {
		t.Errorf("Expected normalized query to contain 'VALUES(...)'")
	}
	expected := "INSERT INTO users (name, email) VALUES (...)"
	if result.PresentableQuery != expected {
		t.Errorf("Expected presentable query to be %q, got %q", expected, result.PresentableQuery)
	}

	// Ensure the normalized query is much shorter than the original
	if len(result.NormalizedQuery) >= len(sql)/2 {
		t.Errorf("Expected normalized query to be much shorter than original")
	}
}

func TestHandlesBulkInsertWithFunctionsAndExpressionsInValues(t *testing.T) {
	sql := `INSERT INTO audit_log (event_time, user_id, action) VALUES
            (NOW(), 1, 'login'),
            (CURRENT_TIMESTAMP, 2, 'logout'),
            (DATE('2023-01-01'), 3, 'update')`
	result := AnalyzeSQL(sql)

	if ops, ok := result.TableOperations["audit_log"]; !ok || !contains(ops, "INSERT") {
		t.Errorf("Expected audit_log table with INSERT operation")
	}
	if !strings.Contains(result.NormalizedQuery, "VALUES(...)") {
		t.Errorf("Expected normalized query to contain 'VALUES(...)'")
	}
	expected := `INSERT INTO audit_log (event_time, user_id, action) VALUES
            (...)`
	if result.PresentableQuery != expected {
		t.Errorf("Expected presentable query with collapsed VALUES")
	}
}

func TestHandlesBulkInsertWithParenthesesInStringValues(t *testing.T) {
	sql := `INSERT INTO comments (text, author) VALUES
            ('This is a comment (with parentheses)', 'user1'),
            ('Another comment (also with parens)', 'user2')`
	result := AnalyzeSQL(sql)

	if ops, ok := result.TableOperations["comments"]; !ok || !contains(ops, "INSERT") {
		t.Errorf("Expected comments table with INSERT operation")
	}
	if !strings.Contains(result.NormalizedQuery, "VALUES(...)") {
		t.Errorf("Expected normalized query to contain 'VALUES(...)'")
	}
	expected := `INSERT INTO comments (text, author) VALUES
            (...)`
	if result.PresentableQuery != expected {
		t.Errorf("Expected presentable query with collapsed VALUES")
	}
}

func TestPreservesWhitespaceBeforeOnConflictAfterValuesClause(t *testing.T) {
	sql := "INSERT INTO users (name, email) VALUES ('Alice', 'alice@example.com') ON CONFLICT (email) DO NOTHING"
	result := AnalyzeSQL(sql)

	if ops, ok := result.TableOperations["users"]; !ok || !contains(ops, "INSERT") {
		t.Errorf("Expected users table with INSERT operation")
	}
	expected := "INSERT INTO users (name, email) VALUES (...) ON CONFLICT (email) DO NOTHING"
	if result.PresentableQuery != expected {
		t.Errorf("Expected presentable query to be %q, got %q", expected, result.PresentableQuery)
	}
}

func TestPreservesWhitespaceBeforeOnConflictWithMultipleValuesTuples(t *testing.T) {
	sql := "INSERT INTO users (name, email) VALUES ('Alice', 'alice@example.com'), ('Bob', 'bob@example.com') ON CONFLICT (email) DO UPDATE SET name = EXCLUDED.name"
	result := AnalyzeSQL(sql)

	if ops, ok := result.TableOperations["users"]; !ok || !contains(ops, "INSERT") {
		t.Errorf("Expected users table with INSERT operation")
	}
	expected := "INSERT INTO users (name, email) VALUES (...) ON CONFLICT (email) DO UPDATE SET name = EXCLUDED.name"
	if result.PresentableQuery != expected {
		t.Errorf("Expected presentable query to be %q, got %q", expected, result.PresentableQuery)
	}
}
