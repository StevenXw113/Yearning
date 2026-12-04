package queryguard

import (
	"engine/internal/sqltext"
	"testing"
)

func TestExplicitSideEffectsFailClosed(t *testing.T) {
	for _, kind := range []string{"mysql", "postgres"} {
		for _, text := range []string{
			"SELECT GET_LOCK('canary',0)", "SELECT SLEEP(1)", "SELECT BENCHMARK(10,1)",
			"SELECT pg_advisory_lock(1)", "SELECT pg_try_advisory_xact_lock(1)", "SELECT pg_sleep(1)",
			"SELECT set_config('search_path','public',false)", "SELECT nextval('seq')", "SELECT custom_read()",
			"SELECT source.lower('x')", `SELECT "custom_read"()`, `SELECT "source"."lower"('x')`,
			"SELECT * FROM t FOR UPDATE", "SELECT * FROM t LOCK IN SHARE MODE", "SELECT 1 INTO OUTFILE '/tmp/x'",
			"SELECT 1; SELECT 2", "SELECT @x := 1", "SELECT * FROM t WHERE id IN (SELECT custom_read())",
			"WITH x AS (DELETE FROM t RETURNING *) SELECT * FROM x", "EXPLAIN ANALYZE SELECT 1",
			"SELECT CAST('x' AS evil_type)", "SELECT CAST('x' AS source.text)",
		} {
			if Check(text, kind) == nil {
				t.Errorf("%s accepted unsafe query %s", kind, text)
			}
		}
	}
	if Check("SELECT json_build_object('x',1)", "mysql") == nil {
		t.Fatal("PG builtin name could resolve to a MySQL user function")
	}
	for _, text := range []string{"SELECT count (1)", "SELECT count/**/(1)", "SELECT `count`(1)", "SELECT `lower`('x')"} {
		if Check(text, "mysql") == nil {
			t.Errorf("MySQL routine name collision accepted: %s", text)
		}
	}
	for _, text := range []string{"SELECT row_number() OVER ()", "SELECT json_object('key',1)"} {
		if Check(text, "mysql") == nil {
			t.Errorf("version-dependent MySQL builtin accepted: %s", text)
		}
	}
	for _, text := range []string{"SELECT evil_type 'x'", "SELECT 'x'::source.evil_type", "SELECT pg_catalog.pg_advisory_lock(1)", `SELECT pg_catalog."LOWER"('x')`} {
		if Check(text, "postgres") == nil {
			t.Errorf("postgres accepted unsafe cast or function %s", text)
		}
	}
}

func TestOrdinaryQueriesPassLexicalBoundary(t *testing.T) {
	for _, kind := range []string{"mysql", "postgres"} {
		for _, text := range []string{
			"SELECT 1", "SELECT id, name FROM users WHERE id=1", "SELECT COUNT(*) FROM users",
			"SELECT lower(name), COALESCE(email,'') FROM users", "SELECT CAST(1.5 AS DECIMAL(10,2)) AS amount",
			"SELECT substring('abc' FROM 1 FOR 2)", "WITH x AS (SELECT id FROM users) SELECT * FROM x",
			"SELECT * FROM a JOIN b ON a.id=b.id", "SHOW CREATE TABLE users", "DESC users", "EXPLAIN SELECT id FROM users",
		} {
			if Check(text, kind) != nil {
				t.Errorf("%s rejected ordinary query %s", kind, text)
			}
		}
	}
	if Check("SELECT pg_catalog.lower('x')", "postgres") != nil {
		t.Fatal("explicit safe catalog builtin rejected")
	}
}

func TestRelationDiscoveryFailsClosedForGroupedJoins(t *testing.T) {
	for _, c := range []struct {
		text string
		refs int
		fail bool
	}{
		{"SELECT * FROM a", 1, false},
		{"SELECT * FROM s.a JOIN s.b ON a.id=b.id", 2, false},
		{"SELECT * FROM a, b WHERE a.id=b.id", 2, false},
		{"SELECT * FROM (SELECT * FROM a) q JOIN b ON q.id=b.id", 2, false},
		{"WITH x AS (SELECT * FROM a) SELECT * FROM x", 1, false},
		{"SELECT substring('abc' FROM 1 FOR 2)", 0, false},
		{"SELECT (SELECT id FROM a), substring('abc' FROM 1 FOR 2)", 1, false},
		{"EXPLAIN TABLE s.hidden_view", 1, false},
		{"SELECT * FROM (s.hidden_view JOIN s.a ON true)", 0, true},
		{"SELECT * FROM (TABLE s.hidden_view) q", 0, true},
		{"SELECT * FROM a STRAIGHT_JOIN s.hidden_view ON true", 2, false},
	} {
		tokens, err := sqltext.Scan(c.text, options("postgres"))
		if err != nil {
			t.Fatal(err)
		}
		refs, err := relations(tokens)
		if (err != nil) != c.fail || err == nil && len(refs) != c.refs {
			t.Errorf("%s refs=%d failed=%t", c.text, len(refs), err != nil)
		}
	}
}

func TestAuditExpressionAndRelationBoundary(t *testing.T) {
	for _, c := range []struct {
		text    string
		refs    int
		blocked bool
	}{
		{"UPDATE probe SET name='x',id=2 WHERE id=1", 1, false},
		{"DELETE FROM probe WHERE id=1", 1, false},
		{"INSERT INTO probe(id,name) VALUES(1,'x'),(2,'y')", 1, false},
		{"CREATE TABLE probe_new(id INT PRIMARY KEY,name VARCHAR(32) DEFAULT 'x')", 1, false},
		{"ALTER TABLE probe ADD COLUMN added INT", 1, false},
		{"DROP TABLE probe", 1, false},
		{"CREATE INDEX idx ON probe(id)", 1, false},
		{"SELECT substring('abc' FROM 1 FOR 2)", 0, false},
		{"UPDATE probe SET name=custom_function() WHERE id=1", 1, true},
		{"INSERT INTO probe(id) VALUES(custom_function())", 1, true},
		{"CREATE TABLE probe_new(id INT DEFAULT custom_function())", 1, true},
		{"SELECT source.integer(1)", 0, true},
		{"SELECT source.check(1)", 0, true},
		{"SELECT varchar(1)", 0, true},
		{"SELECT * FROM probe()", 0, true},
		{"SELECT * FROM source.custom_function()", 0, true},
		{"DELETE FROM probe USING hidden_view WHERE probe.id=hidden_view.id", 2, false},
		{"WITH changed AS (DELETE FROM hidden_view RETURNING *) SELECT * FROM changed", 1, false},
		{"WITH changed AS (UPDATE hidden_view SET id=1 RETURNING *) SELECT * FROM changed", 1, false},
	} {
		tokens, err := sqltext.Scan(c.text, options("postgres"))
		if err != nil {
			t.Fatal(err)
		}
		refs, err := relationReferences(tokens, true)
		blocked := err != nil || checkTokensMode(tokens, "postgres", true, refs) != nil
		if blocked != c.blocked || !blocked && len(refs) != c.refs {
			t.Errorf("%s refs=%d blocked=%t", c.text, len(refs), blocked)
		}
	}
}
