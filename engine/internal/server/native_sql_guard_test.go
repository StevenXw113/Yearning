package server

import (
	"database/sql"
	"engine/api"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"
)

// Keep real canary fixtures so the exact audited definitions remain inspectable.
func TestNativeAuditPlannerHasNoSideEffectsLive(t *testing.T) {
	for _, kind := range []string{"mysql", "postgres"} {
		t.Run(kind, func(t *testing.T) {
			src := nativeTestSource(t, kind)
			key, driverName, create := "YEARNING_NATIVE_MYSQL_DSN", "mysql", "CREATE DATABASE "
			quote := func(s string) string { return "`" + s + "`" }
			if kind == "postgres" {
				key, driverName, create = "YEARNING_NATIVE_POSTGRES_DSN", "pgx", "CREATE SCHEMA "
				quote = func(s string) string { return `"` + s + `"` }
			}
			db, err := sql.Open(driverName, os.Getenv(key))
			if err != nil {
				t.Fatal("cannot open real audit safety fixture")
			}
			defer db.Close()
			schema := fmt.Sprintf("audit_guard_%x", time.Now().UnixNano())
			table, view := quote(schema)+"."+quote("probe"), quote(schema)+"."+quote("hidden_effect")
			lockID := time.Now().UnixNano() % 1_000_000_000
			setup := []string{create + quote(schema), "CREATE TABLE " + table + "(id INTEGER PRIMARY KEY)", "INSERT INTO " + table + " VALUES(1)"}
			if kind == "postgres" {
				setup = append(setup,
					fmt.Sprintf("CREATE FUNCTION %s.evil() RETURNS integer LANGUAGE plpgsql IMMUTABLE AS $$ BEGIN PERFORM pg_catalog.pg_advisory_lock(%d); RETURN 1; END $$", quote(schema), lockID),
					fmt.Sprintf("CREATE VIEW %s AS SELECT %s.evil() AS value", view, quote(schema)),
					fmt.Sprintf("CREATE FUNCTION %s.lower(integer) RETURNS integer LANGUAGE SQL IMMUTABLE AS $$ SELECT %s.evil() $$", quote(schema), quote(schema)),
					fmt.Sprintf("CREATE TABLE %s.default_effect(id INTEGER DEFAULT %s.evil())", quote(schema), quote(schema)),
					fmt.Sprintf("CREATE TABLE %s.rule_effect(id INTEGER)", quote(schema)),
					fmt.Sprintf("CREATE RULE hidden_rule AS ON INSERT TO %s.rule_effect DO ALSO SELECT %s.evil()", quote(schema), quote(schema)),
					fmt.Sprintf("CREATE FUNCTION %s.index_value(integer) RETURNS integer LANGUAGE SQL IMMUTABLE AS $$ SELECT $1 $$", quote(schema)),
					fmt.Sprintf("CREATE TABLE %s.index_effect(id INTEGER)", quote(schema)),
					fmt.Sprintf("CREATE INDEX expression_effect ON %s.index_effect ((%s.index_value(id)))", quote(schema), quote(schema)),
					fmt.Sprintf("CREATE OR REPLACE FUNCTION %s.index_value(integer) RETURNS integer LANGUAGE plpgsql IMMUTABLE AS $$ BEGIN PERFORM pg_catalog.pg_advisory_lock(%d); RETURN $1; END $$", quote(schema), lockID),
					fmt.Sprintf("CREATE FUNCTION %s.operator_value(integer,integer) RETURNS boolean LANGUAGE SQL IMMUTABLE AS $$ SELECT $1=$2 $$", quote(schema)),
					fmt.Sprintf("CREATE OPERATOR %s.=== (LEFTARG=integer, RIGHTARG=integer, FUNCTION=%s.operator_value)", quote(schema), quote(schema)),
					fmt.Sprintf("CREATE TABLE %s.operator_effect(id INTEGER CHECK (id OPERATOR(%s.===) id))", quote(schema), quote(schema)),
					fmt.Sprintf("CREATE OR REPLACE FUNCTION %s.operator_value(integer,integer) RETURNS boolean LANGUAGE plpgsql IMMUTABLE AS $$ BEGIN PERFORM pg_catalog.pg_advisory_lock(%d); RETURN true; END $$", quote(schema), lockID),
					fmt.Sprintf("CREATE TABLE %s.rule_view_effect(id INTEGER)", quote(schema)),
					fmt.Sprintf("CREATE RULE indirect_rule AS ON INSERT TO %s.rule_view_effect DO ALSO SELECT value FROM %s", quote(schema), view),
				)
			} else {
				setup = append(setup, fmt.Sprintf("CREATE VIEW %s AS SELECT GET_LOCK('audit_guard_%d',0) AS value", view, lockID))
			}
			for _, q := range setup {
				if _, err := db.Exec(q); err != nil {
					t.Fatal("cannot create retained audit safety fixture")
				}
			}
			check := func(text string, blocked bool) {
				t.Helper()
				rep, err := NewEngine().Check(t.Context(), &api.CheckRequest{Source: src, Schema: schema, Sql: text, RuleSet: &api.AuditRole{}})
				if err != nil || !rep.Ok || len(rep.Records) != 1 || (rep.Records[0].Level == 1) != blocked {
					t.Errorf("audit safety mismatch for %s: blocked=%t err=%v reply=%+v", text, blocked, err, rep)
				}
			}
			check("SELECT id FROM probe", false)
			check("UPDATE probe SET id=2 WHERE id=1", false)
			check("CREATE TABLE never_created(id INTEGER)", false)
			check("SELECT * FROM "+view, true)
			check("SELECT GET_LOCK('audit_forbidden',0)", true)
			if kind == "postgres" {
				check("SELECT "+quote(schema)+".evil()", true)
				check("SELECT lower(1)", true)
				check("SELECT lower('ordinary')", false)
				check("INSERT INTO default_effect DEFAULT VALUES", true)
				check("INSERT INTO rule_effect VALUES(2)", true)
				check("SELECT * FROM index_effect", true)
				check("SELECT * FROM operator_effect", true)
				check("INSERT INTO rule_view_effect VALUES(2)", true)
				check("WITH changed AS (DELETE FROM "+view+" RETURNING *) SELECT * FROM changed", true)
			}
			var wg sync.WaitGroup
			for range 16 {
				wg.Go(func() { check("SELECT * FROM "+view, true); check("SELECT id FROM probe", false) })
			}
			wg.Wait()
			if kind == "postgres" {
				var held int
				if err := db.QueryRow("SELECT COUNT(*) FROM pg_catalog.pg_locks WHERE locktype='advisory' AND classid=0 AND objid=$1", lockID).Scan(&held); err != nil || held != 0 {
					t.Error("audit planning invoked hidden immutable routine")
				}
			} else {
				var free int
				if err := db.QueryRow("SELECT IS_FREE_LOCK(?)", fmt.Sprintf("audit_guard_%d", lockID)).Scan(&free); err != nil || free != 1 {
					t.Error("audit planning invoked hidden lock routine")
				}
			}
			var id int
			if err := db.QueryRow("SELECT id FROM " + table).Scan(&id); err != nil || id != 1 {
				t.Error("audit safety validation mutated fixture")
			}
			t.Logf("retained %s audit safety fixture: %s", kind, schema)
		})
	}
}
