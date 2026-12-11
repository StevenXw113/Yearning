package datasource

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	model "engine/internal/sourceconn"
	"github.com/cookieY/sqlx"
	_ "github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func TestQueryMaskingAndGuardLive(t *testing.T) {

	for _, kind := range []string{"mysql", "postgres"} {
		t.Run(kind, func(t *testing.T) {
			key, driverName, dbType := "YEARNING_NATIVE_MYSQL_DSN", "mysql", 0
			if kind == "postgres" {
				key, driverName, dbType = "YEARNING_NATIVE_POSTGRES_DSN", "pgx", model.DBTypePostgreSQL
			}
			if os.Getenv(key) == "" {
				t.Skip("real SQL source requires " + key)
			}
			db, err := sqlx.Connect(driverName, os.Getenv(key))
			if err != nil {
				t.Fatal("cannot connect real query test source")
			}
			defer db.Close()
			schema := fmt.Sprintf("mask_guard_%x", time.Now().UnixNano())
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
					t.Errorf("clean masking fixture: %v", err)
				}
			}()
			table := quote(schema) + "." + quote("probe")
			view := quote(schema) + "." + quote("renamed_view")
			for _, statement := range []string{
				create + quote(schema),
				"CREATE TABLE " + table + " (id INTEGER PRIMARY KEY, email VARCHAR(100))",
				"INSERT INTO " + table + " VALUES (1, 'security-canary@example.test')",
				"CREATE VIEW " + view + " AS SELECT email AS visible FROM " + table,
			} {
				if _, err := db.Exec(statement); err != nil {
					t.Fatal("cannot prepare retained masking fixture")
				}
			}
			for _, statement := range []string{
				"SELECT email AS visible FROM probe",
				"SELECT CONCAT(email,'-suffix') AS visible FROM probe",
				"SELECT email, id FROM probe",
			} {
				runner := &MultiSQLRunner{SQL: statement, InsulateWordList: wordMap([]string{"email"})}
				result, err := runner.Run(db, schema, dbType)
				if err != nil || len(result.Data) != 1 {
					t.Fatalf("ordinary masked read failed: %v", err)
				}
				for _, value := range result.Data[0] {
					if value != "******" {
						t.Fatal("alias or expression bypassed configured masking")
					}
				}
			}
			for _, statement := range []string{
				"SELECT * FROM renamed_view",
				"SELECT CAST(email AS INTEGER) AS visible FROM probe",
				"SELECT unknown_function()",
			} {
				result, err := (&MultiSQLRunner{SQL: statement, InsulateWordList: wordMap([]string{"email"})}).Run(db, schema, dbType)
				encoded, _ := json.Marshal(result)
				if err == nil || strings.Contains(err.Error(), "security-canary") || strings.Contains(string(encoded), "security-canary") {
					t.Fatal("unsafe or failing protected query did not fail without exposing data")
				}
			}
			var wg sync.WaitGroup
			for worker := range 16 {
				wg.Go(func() {
					result, err := (&MultiSQLRunner{Actor: fmt.Sprintf("masking-worker-%d", worker), SQL: "SELECT id FROM probe"}).Run(db, schema, dbType)
					if err != nil || len(result.Data) != 1 || result.Data[0]["id"] != "1" {
						t.Error("concurrent ordinary query failed")
					}
				})
			}
			wg.Wait()
			if db.Stats().InUse != 0 {
				t.Fatal("real query retained an active connection")
			}
		})
	}
}
