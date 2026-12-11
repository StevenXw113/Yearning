package queryguard

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func TestQueryGuardLive(t *testing.T) {
	for _, kind := range []string{"mysql", "postgres"} {
		t.Run(kind, func(t *testing.T) {
			key, driverName := "YEARNING_NATIVE_MYSQL_DSN", "mysql"
			if kind == "postgres" {
				key, driverName = "YEARNING_NATIVE_POSTGRES_DSN", "pgx"
			}
			if os.Getenv(key) == "" {
				t.Skip("real query guard test requires " + key)
			}
			db, err := sql.Open(driverName, os.Getenv(key))
			if err != nil || db.Ping() != nil {
				t.Fatal("cannot connect real guard test source")
			}
			defer db.Close()
			ctx := context.Background()
			schema := fmt.Sprintf("guard_live_%x", time.Now().UnixNano())
			quote := func(s string) string { return "`" + s + "`" }
			create := "CREATE DATABASE "
			if kind == "postgres" {
				quote = func(s string) string { return `"` + s + `"` }
				create = "CREATE SCHEMA "
			}

			defer func() {
				if os.Getenv("YEARNING_KEEP_TEST_DATA") == "1" {
					return
				}
				drop := "DROP DATABASE IF EXISTS " + quote(schema)
				if kind == "postgres" {
					drop = "DROP SCHEMA IF EXISTS " + quote(schema) + " CASCADE"
				}
				if _, err := db.Exec(drop); err != nil {
					t.Errorf("clean query guard fixture: %v", err)
				}
			}()

			table := quote(schema) + "." + quote("probe")
			view := quote(schema) + "." + quote("hidden_effect")
			for _, text := range []string{create + quote(schema), "CREATE TABLE " + table + "(id INTEGER PRIMARY KEY)", "INSERT INTO " + table + " VALUES (1)"} {
				if _, err := db.Exec(text); err != nil {
					t.Fatal("cannot prepare query guard fixture")
				}
			}
			lockID := time.Now().UnixNano() % 1_000_000_000
			if kind == "postgres" {
				for _, text := range []string{
					fmt.Sprintf("CREATE FUNCTION %s.evil() RETURNS integer LANGUAGE plpgsql IMMUTABLE AS $$ BEGIN PERFORM pg_catalog.pg_advisory_lock(%d); RETURN 1; END $$", quote(schema), lockID),
					fmt.Sprintf("CREATE VIEW %s AS SELECT %s.evil() AS value", view, quote(schema)),
					fmt.Sprintf("CREATE FUNCTION %s.lower(integer) RETURNS integer LANGUAGE SQL IMMUTABLE AS $$ SELECT %s.evil() $$", quote(schema), quote(schema)),
					fmt.Sprintf("CREATE TYPE %s.custom_enum AS ENUM ('x')", quote(schema)),
					fmt.Sprintf("CREATE TABLE %s.custom_type_probe(value %s.custom_enum)", quote(schema), quote(schema)),
					fmt.Sprintf("CREATE TABLE %s.rls_probe(id INTEGER)", quote(schema)),
					fmt.Sprintf("ALTER TABLE %s.rls_probe ENABLE ROW LEVEL SECURITY", quote(schema)),
				} {
					if _, err := db.Exec(text); err != nil {
						t.Fatal("cannot prepare PostgreSQL canary fixture")
					}
				}
			} else {
				for _, text := range []string{
					fmt.Sprintf("CREATE VIEW %s AS SELECT GET_LOCK('guard_canary_%d',0) AS value", view, lockID),
					fmt.Sprintf("CREATE FUNCTION %s.`count`(value INTEGER) RETURNS INTEGER DETERMINISTIC RETURN GET_LOCK('guard_canary_%d',0)", quote(schema), lockID),
				} {
					if _, err := db.Exec(text); err != nil {
						t.Fatal("cannot prepare MySQL canary routine")
					}
				}
			}
			run := func(text string, blocked bool) {
				t.Helper()
				tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
				if err != nil {
					t.Error("readonly guard transaction unavailable")
					return
				}
				defer tx.Rollback()
				if kind == "postgres" {
					_, err = tx.Exec("SET LOCAL search_path TO pg_catalog")
				} else {
					_, err = tx.Exec("USE " + quote(schema))
				}
				if err != nil {
					t.Error("query namespace isolation failed")
					return
				}
				safe, err := Prepare(ctx, tx, text, schema, kind)
				if blocked {
					if err == nil {
						t.Error("unsafe relation reached native prepare")
					}
					return
				}
				if err != nil {
					t.Error("ordinary query rejected by catalog guard")
					return
				}
				var id int
				if err := tx.QueryRow(safe).Scan(&id); err != nil || id != 1 {
					t.Error("safe ordinary query execution failed")
				}
			}
			run("SELECT id FROM probe", false)
			run("SELECT * FROM "+view, true)
			run("SELECT * FROM ("+view+" JOIN "+table+" ON true)", true)
			if kind == "mysql" {
				run("SELECT count (1)", true)
				run("SELECT count/**/(1)", true)
				run("SELECT `count`(1)", true)
				run("SELECT count(id) FROM probe", false)
			}
			if kind == "postgres" {
				run("SELECT * FROM "+quote(schema)+".custom_type_probe", true)
				run("SELECT * FROM "+quote(schema)+".rls_probe", true)
				// Unqualified builtin names cannot fall back to a source-schema overload.
				tx, _ := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
				_, _ = tx.Exec("SET LOCAL search_path TO pg_catalog")
				safe, err := Prepare(ctx, tx, "SELECT lower(1)", schema, kind)
				if err != nil {
					t.Fatal("builtin guard unavailable")
				}
				var value string
				if err := tx.QueryRow(safe).Scan(&value); err == nil {
					t.Error("source-schema overload unexpectedly resolved")
				}
				_ = tx.Rollback()
				var held int
				if err := db.QueryRow("SELECT COUNT(*) FROM pg_catalog.pg_locks WHERE locktype='advisory' AND classid=0 AND objid=$1", lockID).Scan(&held); err != nil || held != 0 {
					t.Error("blocked function or view acquired advisory lock")
				}
			} else {
				var free int
				if err := db.QueryRow("SELECT IS_FREE_LOCK(?)", fmt.Sprintf("guard_canary_%d", lockID)).Scan(&free); err != nil || free != 1 {
					t.Error("blocked view acquired named lock")
				}
			}
			var wg sync.WaitGroup
			for range 16 {
				wg.Go(func() { run("SELECT id FROM probe", false) })
			}
			wg.Wait()
			if db.Stats().InUse != 0 {
				t.Fatal("concurrent query guard leaked transaction")
			}
			t.Logf("isolated %s fixture: %s", strings.ToUpper(kind), schema)
		})
	}
}
