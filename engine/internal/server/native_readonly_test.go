package server

import (
	"engine/api"
	"engine/internal/sqltext"
	mysql "github.com/go-sql-driver/mysql"
	"testing"
)

func TestNativeReadOnlyFacts(t *testing.T) {
	for _, c := range []struct {
		text     string
		readonly bool
	}{
		{"SELECT 1", true}, {"SHOW CREATE TABLE t", true}, {"DESC t", true},
		{"WITH x AS (SELECT $$DELETE FROM t$$) SELECT * FROM x", true},
		{"WITH x AS (DELETE FROM t RETURNING *) SELECT * FROM x", false},
		{"EXPLAIN SELECT 1", true}, {"EXPLAIN ANALYZE DELETE FROM t", false},
		{"EXPLAIN (ANALYZE TRUE) SELECT 1", false}, {"SELECT * INTO new_t FROM t", false},
		{"SELECT * FROM t FOR UPDATE", false},
		{"SELECT * FROM t FOR /* lock */ UPDATE NOWAIT", false},
		{"SELECT * FROM t FOR SHARE SKIP LOCKED", false},
		{"SELECT * FROM t FOR NO KEY UPDATE", false},
		{"SELECT * FROM t FOR KEY SHARE", false},
		{"SELECT * FROM t LOCK IN SHARE MODE", false},
		{"SELECT substring('abc' FROM 1 FOR 2)", true},
		{"SELECT 'FOR UPDATE'", true},
	} {
		tokens, err := sqltext.Scan(c.text, sqltext.Options{Dialect: sqltext.Postgres})
		if err != nil {
			t.Fatal(err)
		}
		if got := nativeReadOnly(tokens); got != c.readonly {
			t.Errorf("%s readonly=%v", c.text, got)
		}
	}
}

func TestNativeMySQLDSNIsStructured(t *testing.T) {
	src := &api.DataSource{Ip: "::1", Port: 3306, Username: "u", Password: "p@:/?a=b"}
	schema := "db?multiStatements=true"
	config, err := mysqlConfig(src, schema)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := mysql.ParseDSN(config.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DBName != schema || cfg.MultiStatements || cfg.Passwd != src.Password || cfg.Addr != "[::1]:3306" {
		t.Fatal("DSN changed connection fields")
	}
}
