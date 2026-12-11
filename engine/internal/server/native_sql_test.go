package server

import (
	"context"
	"database/sql"
	"engine/api"
	"engine/internal/sqltext"
	"engine/sqlpool"
	mysql "github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5"
	"net"
	"os"
	"strconv"
	"strings"
	"testing"
)

func nativeTestSource(t *testing.T, kind string) *api.DataSource {
	t.Helper()
	key := "YEARNING_NATIVE_MYSQL_DSN"
	if kind == "postgres" {
		key = "YEARNING_NATIVE_POSTGRES_DSN"
	}
	dsn := os.Getenv(key)
	if dsn == "" {
		t.Skip("native integration requires " + key)
	}
	s := &api.DataSource{Kind: kind}
	if kind == "mysql" {
		c, err := mysql.ParseDSN(dsn)
		if err != nil {
			t.Fatal("invalid native MySQL test config")
		}
		host, port, err := net.SplitHostPort(c.Addr)
		if err != nil {
			t.Fatal(err)
		}
		n, _ := strconv.Atoi(port)
		s.Ip, s.Port, s.Username, s.Password = host, int32(n), c.User, c.Passwd
	} else {
		c, err := pgx.ParseConfig(dsn)
		if err != nil {
			t.Fatal("invalid native PostgreSQL test config")
		}
		s.Username, s.Password = c.User, c.Password
		s.Connection = &api.ConnectionConfig{Kind: "postgres", Postgres: &api.PostgresConnectionConfig{Address: c.Host, Port: int(c.Port), Database: c.Database, SSLMode: "disable"}}
	}
	return s
}

func nativeTestDB(t *testing.T, kind string) (*sql.DB, *api.DataSource) {
	t.Helper()
	s := nativeTestSource(t, kind)
	var db *sqlpool.Lease
	var err error
	if kind == "mysql" {
		db, err = mysqlPool(s, "native_audit")
	} else {
		admin, openErr := sql.Open("pgx", os.Getenv("YEARNING_NATIVE_POSTGRES_DSN"))
		if openErr != nil {
			t.Fatal("open PostgreSQL fixture administrator")
		}
		_, schemaErr := admin.ExecContext(t.Context(), "CREATE SCHEMA IF NOT EXISTS native_audit")
		_ = admin.Close()
		if schemaErr != nil {
			t.Fatal("create dedicated PostgreSQL audit schema")
		}
		db, err = connectPostgreSQL(t.Context(), s, "native_audit")
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	// Test instances are explicitly configured; fixtures use their dedicated schema.
	for _, q := range []string{"CREATE TABLE IF NOT EXISTS native_probe (id INT PRIMARY KEY, name VARCHAR(32))", "DELETE FROM native_probe", "INSERT INTO native_probe(id,name) VALUES(1,'before'),(2,'before'),(3,'before')", "CREATE TABLE IF NOT EXISTS t (id INT PRIMARY KEY,name VARCHAR(32))"} {
		if _, err := db.ExecContext(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	return db.DB, s
}

func TestNativeAudit(t *testing.T) {
	for _, kind := range []string{"mysql", "postgres"} {
		t.Run(kind, func(t *testing.T) {
			if kind == "postgres" {
				testPostgresNativeAudit(t)
				return
			}
			db, src := nativeTestDB(t, kind)
			for _, c := range []struct {
				name, sql string
				role      *api.AuditRole
				blocked   bool
			}{
				{"valid", "SELECT id FROM native_probe", &api.AuditRole{}, false},
				{"syntax", "SELEC id FROM native_probe", &api.AuditRole{}, true},
				{"missing-table", "SELECT id FROM native_missing", &api.AuditRole{}, true},
				{"where-rule", "UPDATE native_probe SET name='changed'", &api.AuditRole{DmlWhere: true}, true},
				{"valid-update", "UPDATE native_probe SET name='changed' WHERE id=1", &api.AuditRole{DmlWhere: true}, false},
				{"warning", "DELETE FROM native_probe", &api.AuditRole{DmlWhere: true, RuleLevels: map[string]string{"DMLWhere": "warn"}}, false},
				{"observe", "DELETE FROM native_probe", &api.AuditRole{DmlWhere: true, RuleLevels: map[string]string{"DMLWhere": "observe"}}, false},
				{"insert-limit", "INSERT INTO native_probe(id,name) VALUES(10,'x'),(11,'y'),(12,'z')", &api.AuditRole{MaxAffectRows: 2}, true},
				{"ddl-prepare", "CREATE TABLE native_never_created(id INT PRIMARY KEY)", &api.AuditRole{}, false},
				{"ddl-alter", "ALTER TABLE native_probe ADD COLUMN never_added INT", &api.AuditRole{DdlAllowColumnType: true, DdlAllowChangeColumnPosition: true}, false},
				{"ddl-drop", "DROP TABLE native_probe", &api.AuditRole{DdlEnableDropTable: true}, false},
				{"drop-comments", "/* review */ DROP/**/TABLE native_probe", &api.AuditRole{}, false},
				{"truncate-comments", "/* review */ TRUNCATE TABLE native_probe", &api.AuditRole{DdlForbidTruncate: true}, false},
				{"keywords", "CREATE TABLE native_keyword_probe(id INT)", &api.AuditRole{CheckIdentifier: true}, false},
				{"reserved-name", "CREATE TABLE native_keyword_probe(\"select\" INT)", &api.AuditRole{CheckIdentifier: true}, true},
			} {
				t.Run(c.name, func(t *testing.T) {
					if c.name == "reserved-name" && kind == "mysql" {
						c.sql = "CREATE TABLE native_keyword_probe(`select` INT)"
					}
					rep, err := NewEngine().Check(t.Context(), &api.CheckRequest{Source: src, Schema: "native_audit", Sql: c.sql, RuleSet: c.role})
					needsDBA := c.name == "ddl-drop" || c.name == "drop-comments" || c.name == "truncate-comments"
					wantRecords := 1
					if needsDBA {
						wantRecords++
					}
					if err != nil || !rep.Ok || len(rep.Records) != wantRecords {
						t.Fatalf("native check failed: err=%v reply=%+v", err, rep)
					}
					if needsDBA && (!rep.Records[1].RequiresDBAApproval || rep.Records[1].Level != 1 || rep.Records[1].RuleID == "") {
						t.Fatal("destructive operation lost mandatory DBA approval")
					}
					rec := rep.Records[0]
					if c.name == "reserved-name" && !strings.Contains(rec.Error, "NAMING_IDENTIFIER_NO_KEYWORD") {
						t.Fatalf("reserved-name policy did not run: %+v", rec)
					}
					if c.name == "valid-update" && rec.AffectRows == 0 {
						t.Fatalf("native plan estimate missing: %+v", rec)
					}
					if (rec.Level == 1) != c.blocked {
						t.Fatalf("blocked=%v record=%+v", c.blocked, rec)
					}
					if c.name == "warning" && rec.Level != 2 {
						t.Fatalf("warning lost: %+v", rec)
					}
					if c.name == "observe" && rec.Level != 3 {
						t.Fatalf("observe lost: %+v", rec)
					}
				})
			}
			// Native audit must not execute any submitted DML or DDL.
			var count int
			if err := db.QueryRow("SELECT COUNT(*) FROM native_probe WHERE name='before'").Scan(&count); err != nil || count != 3 {
				t.Fatalf("audit mutated rows: %d %v", count, err)
			}
			if _, err := db.Query("SELECT never_added FROM native_probe"); err == nil {
				t.Fatal("audit executed ALTER TABLE")
			}
			if _, err := db.Query("SELECT * FROM native_never_created"); err == nil {
				t.Fatal("audit executed CREATE TABLE")
			}
			for _, q := range []string{"SELECT 1; SELECT 2", "SELECT id FROM native_probe"} {
				rep, err := NewEngine().Query(t.Context(), &api.QueryRequest{Kind: kind, Source: src, Schema: "native_audit", Sql: q, InsulateWordList: "phone,email"})
				if err != nil || !rep.Ok || len(rep.Records) == 0 {
					t.Fatalf("query preflight: %v %+v", err, rep)
				}
				for _, r := range rep.Records {
					if r.Level != 0 || len(r.InsulateWordList) != 2 {
						t.Fatalf("query record: %+v", r)
					}
				}
			}
			show := "SHOW CREATE TABLE native_probe"
			showReply, err := NewEngine().Query(t.Context(), &api.QueryRequest{Kind: kind, Source: src, Schema: "native_audit", Sql: show})
			if err != nil || !showReply.Ok || len(showReply.Records) != 1 || showReply.Records[0].Level != 0 {
				t.Fatalf("native SHOW preflight failed: %v %+v", err, showReply)
			}
			// PostgreSQL commit and rollback use its approval contract in TestPostgresFullLive.
			for _, c := range []struct {
				name, sql string
				limit     uint32
				ok        bool
				changed   int
			}{
				{"commit", "UPDATE native_probe SET name='committed' WHERE id=1", 1, true, 1},
				{"syntax-rollback", "UPDATE native_probe SET name='committed' WHERE id=1; UPDTE native_probe SET name='bad'", 0, false, 0},
				{"limit-rollback", "UPDATE native_probe SET name='committed'", 1, false, 0},
			} {
				t.Run("execute-"+c.name, func(t *testing.T) {
					if _, err := db.Exec("UPDATE native_probe SET name='before'"); err != nil {
						t.Fatal(err)
					}
					rep, err := NewEngine().Exec(t.Context(), &api.ExecRequest{Source: src, Order: &api.Order{Sql: c.sql, Type: 1, DataBase: "native_audit"}, RuleSet: &api.AuditRole{DmlTransaction: true, MaxAffectRows: c.limit}})
					if err != nil || rep.Ok != c.ok {
						t.Fatalf("execution: %v %+v", err, rep)
					}
					var changed int
					if err := db.QueryRow("SELECT COUNT(*) FROM native_probe WHERE name='committed'").Scan(&changed); err != nil || changed != c.changed {
						t.Fatalf("transaction state changed=%d want=%d err=%v", changed, c.changed, err)
					}
				})
			}
			rep, _ := NewEngine().Query(t.Context(), &api.QueryRequest{Kind: kind, Source: src, Schema: "native_audit", Sql: "SELECT * FORM native_probe"})
			if rep.Ok && len(rep.Records) > 0 && rep.Records[0].Level != 1 {
				t.Fatal("query syntax accepted")
			}
		})
	}
}

func testPostgresNativeAudit(t *testing.T) {
	t.Helper()
	db, src := nativeTestDB(t, "postgres")
	for _, tc := range []struct {
		name, text, mode, rule, level string
		blocked                       bool
	}{
		{name: "valid", text: "SELECT id FROM native_probe", mode: "query"},
		{name: "syntax", text: "SELEC id FROM native_probe", mode: "query", blocked: true},
		{name: "missing-table", text: "SELECT id FROM native_missing", mode: "query", blocked: true},
		{name: "where-rule", text: "UPDATE native_probe SET name='changed'", mode: "write", rule: "PostgresWritePredicate", blocked: true},
		{name: "valid-update", text: "UPDATE native_probe SET name='changed' WHERE id=1", mode: "write", rule: "PostgresWritePredicate"},
		{name: "warning", text: "DELETE FROM native_probe", mode: "write", rule: "PostgresWritePredicate", level: "warn"},
		{name: "observe", text: "DELETE FROM native_probe", mode: "write", rule: "PostgresWritePredicate", level: "observe"},
		{name: "ddl-prepare", text: "CREATE TABLE native_never_created(id INT PRIMARY KEY)", mode: "write"},
		{name: "ddl-alter", text: "ALTER TABLE native_probe ADD COLUMN never_added INT", mode: "write"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rules := &api.AuditRole{PostgresRules: api.PostgresRules{RuleEnabled: map[string]bool{"PostgresSyntaxValidation": true, "PostgresObjectResolution": true}, RuleLevel: map[string]string{}}}
			if tc.rule != "" {
				rules.RuleEnabled[tc.rule] = true
				if tc.level != "" {
					rules.RuleLevel[tc.rule] = tc.level
				}
			}
			rep, err := NewEngine().Check(t.Context(), &api.CheckRequest{Source: src, Schema: "native_audit", Sql: tc.text, Mode: tc.mode, RuleSet: rules})
			if err != nil || rep == nil || !rep.Ok || len(rep.Records) == 0 {
				t.Fatalf("native PostgreSQL check unavailable: %v %+v", err, rep)
			}
			rec := rep.Records[0]
			if (rec.Level == 1) != tc.blocked || tc.level == "warn" && rec.Level != 2 || tc.level == "observe" && rec.Level != 3 {
				t.Fatalf("unexpected PostgreSQL finding: level=%d error=%s", rec.Level, rec.Error)
			}
		})
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM native_probe WHERE name='before'").Scan(&count); err != nil || count != 3 {
		t.Fatalf("PostgreSQL audit mutated rows: %d %v", count, err)
	}
	for _, query := range []string{"SELECT never_added FROM native_probe", "SELECT * FROM native_never_created"} {
		rows, err := db.Query(query)
		if err == nil {
			_ = rows.Close()
			t.Fatal("PostgreSQL audit executed submitted DDL")
		}
	}
}

func TestNativeBatchAndPlanFacts(t *testing.T) {
	for _, d := range []sqltext.Dialect{sqltext.MySQL, sqltext.Postgres} {
		stmts := []string{"ALTER TABLE t ADD a INT", "ALTER TABLE t ADD b INT"}
		got := appendBatchPolicyCheck(nil, stmts, sqltext.Options{Dialect: d}, &api.AuditRole{RuleLevels: map[string]string{"DDLAllowMultiAlter": "warn"}})
		if len(got) != 1 || got[0].Level != 2 {
			t.Fatalf("batch alter policy: %+v", got)
		}
	}
	pg := []any{map[string]any{"Plan": map[string]any{"Node Type": "ModifyTable", "Plan Rows": float64(0), "Plans": []any{map[string]any{"Plan Rows": float64(2), "Plans": []any{map[string]any{"Plan Rows": float64(1000)}}}}}}}
	if got := planRows(pg, sqltext.Postgres); got != 2 {
		t.Fatalf("PG target rows %d want 2", got)
	}
	for _, q := range []string{"DO $$ BEGIN DELETE FROM t; END $$", "SET sql_mode='ANSI_QUOTES'", "CALL procedure_x()"} {
		toks, err := sqltext.Scan(q, sqltext.Options{Dialect: sqltext.Postgres})
		if err != nil || nativeAuditSupported(toks) == nil {
			t.Fatalf("opaque SQL accepted: %q %v", q, err)
		}
	}
}

func TestNativeAuditRequiresReachableSource(t *testing.T) {
	for _, kind := range []string{"mysql", "postgres"} {
		rep, err := NewEngine().Check(context.Background(), &api.CheckRequest{Source: &api.DataSource{Kind: kind}, Sql: "SELECT 1", RuleSet: &api.AuditRole{}})
		if err != nil || rep.Ok || !strings.Contains(rep.Error, "数据源") {
			t.Fatalf("missing source accepted: %+v %v", rep, err)
		}
	}
}

// checkPolicyRequest tests only local rules. Live grammar/semantic validation
// and non-mutation are exercised by TestNativeAudit against both real servers.
func checkPolicyRequest(ctx context.Context, req *api.CheckRequest) (*api.CheckReply, error) {
	kind := req.Source.GetKind()
	if kind != "mysql" && kind != "postgres" {
		return NewEngine().Check(ctx, req)
	}
	d := sqltext.MySQL
	if kind == "postgres" {
		d = sqltext.Postgres
	}
	stmts, err := sqltext.Split(req.Sql, sqltext.Options{Dialect: d})
	if err != nil {
		return &api.CheckReply{Error: err.Error()}, nil
	}
	var recs []*api.Record
	for _, s := range stmts {
		rec, _ := auditSQLStatement(ctx, d, s, req.Schema, req.RuleSet, reviewRules(req.RuleSet, d))
		recs = append(recs, rec)
	}
	return &api.CheckReply{Ok: true, Records: appendMultiDDLCheck(recs, stmts, req.RuleSet)}, nil
}
