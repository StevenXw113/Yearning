package datasource

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"encoding/json"
	"engine/api"
	"engine/postgresconn"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	model "engine/internal/sourceconn"
	"github.com/cookieY/sqlx"
)

// Uses only the isolated fixture deployed by testdata/postgresql. No credentials
// are accepted on the command line or written into test output.
func TestPostgresQueryRunnerLive(t *testing.T) {
	path := os.Getenv("YEARNING_POSTGRES_VALIDATION")
	if path == "" {
		t.Skip("set YEARNING_POSTGRES_VALIDATION to an isolated instance config")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Host, Database, Admin, Query string
		Port                         int
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		t.Fatal(err)
	}
	if port := os.Getenv("YEARNING_POSTGRES_PORT"); port != "" {
		cfg.Port, err = strconv.Atoi(port)
		if err != nil {
			t.Fatal(err)
		}
	}

	ctx := context.Background()
	open := func(user, password string) *sql.DB {
		t.Helper()
		db, err := postgresconn.Open(ctx, postgresconn.Config{Address: cfg.Host, Port: cfg.Port, Database: cfg.Database, SSLMode: "disable", Username: user, Password: password})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		return db
	}
	admin := open("postgres", cfg.Admin)
	queryDB := open("yearning_query", cfg.Query)
	db := sqlx.NewDb(queryDB, "pgx")
	table := fmt.Sprintf("app.query_validation_%d", time.Now().UnixNano())
	if _, err := admin.Exec("CREATE TABLE " + table + "(id integer PRIMARY KEY,note text);INSERT INTO " + table + " VALUES(1,'first'),(2,'second');GRANT SELECT ON " + table + " TO yearning_query"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Exec("DROP TABLE IF EXISTS " + table) })
	policy := &api.AuditRole{PostgresRules: api.PostgresRules{PostgresMaxResultRows: 10, PostgresMaxResultBytes: 1024, PostgresMaxUserConcurrency: 1}}
	conn, err := queryDB.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	defer conn.Raw(func(any) error { return driver.ErrBadConn })
	tx, err := conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := postgresconn.Configure(ctx, tx, policy.PostgresRules, true); err != nil {
		t.Fatal(err)
	}
	var capability api.PostgresCapability
	if err := tx.QueryRowContext(ctx, "SELECT current_setting('server_version_num')::int,version(),(pg_catalog.pg_control_system()).system_identifier::text,current_user").Scan(&capability.Version, &capability.Product, &capability.SystemID, &capability.Role); err != nil {
		t.Fatal(err)
	}
	var settings []byte
	if err := tx.QueryRowContext(ctx, `SELECT jsonb_object_agg(name,setting) FROM pg_catalog.pg_settings WHERE name IN ('work_mem','hash_mem_multiplier','temp_file_limit','max_parallel_workers_per_gather','statement_timeout','lock_timeout','idle_in_transaction_session_timeout','search_path','TimeZone','standard_conforming_strings')`).Scan(&settings); err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(settings)
	capability.SettingsHash = hex.EncodeToString(hash[:])
	capability.ValidUntil = time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	capability.Cancellation, capability.TempLimit, capability.Monitoring = true, true, true
	encoded, _ := json.Marshal(capability)
	policy.PostgresCapabilityJSON = string(encoded)
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	run := func(sql string, rules *api.AuditRole) (*Query, error) {
		return (&MultiSQLRunner{Actor: "isolated-query-validator", SQL: sql, Rules: rules}).Run(db, "app", model.DBTypePostgreSQL)
	}
	t.Run("read_with_query_role", func(t *testing.T) {
		result, err := run("SELECT id,note FROM "+table+" WHERE id=1", policy)
		if err != nil || len(result.Data) != 1 || result.Data[0]["note"] != "first" {
			t.Fatalf("query result=%+v err=%v", result, err)
		}
	})
	t.Run("result_row_budget", func(t *testing.T) {
		copy := *policy
		copy.PostgresMaxResultRows = 1
		result, err := run("SELECT id FROM "+table, &copy)
		if err == nil || result != nil || !strings.Contains(err.Error(), "返回行数") {
			t.Fatalf("row budget ignored: result=%v err=%v", result, err)
		}
	})
	t.Run("result_byte_budget", func(t *testing.T) {
		copy := *policy
		copy.PostgresMaxResultBytes = 5
		result, err := run("SELECT note FROM "+table+" WHERE id=1", &copy)
		if err == nil || result != nil || !strings.Contains(err.Error(), "返回字节数") {
			t.Fatalf("byte budget ignored: result=%v err=%v", result, err)
		}
	})
	t.Run("capability_role_drift", func(t *testing.T) {
		copy := *policy
		copy.RuleEnabled = map[string]bool{"PostgresAuditEvidence": true}
		wrong := capability
		wrong.Role = "another_role"
		encoded, _ := json.Marshal(wrong)
		copy.PostgresCapabilityJSON = string(encoded)
		if _, err := run("SELECT id FROM "+table, &copy); err == nil || !strings.Contains(err.Error(), "PostgresAuditEvidence") {
			t.Fatalf("role drift allowed: %v", err)
		}
	})
	t.Run("same_user_concurrency", func(t *testing.T) {
		blocker, err := admin.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer blocker.Rollback()
		if _, err := blocker.Exec("LOCK TABLE " + table + " IN ACCESS EXCLUSIVE MODE"); err != nil {
			t.Fatal(err)
		}
		completed := make(chan error, 1)
		go func() { _, err := run("SELECT id FROM "+table, policy); completed <- err }()
		defer func() {
			_ = blocker.Rollback()
			select {
			case <-completed:
			case <-time.After(5 * time.Second):
				t.Error("query did not stop")
			}
		}()
		deadline := time.Now().Add(5 * time.Second)
		for {
			var waiting bool
			if err := admin.QueryRow("SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE usename='yearning_query' AND wait_event_type='Lock')").Scan(&waiting); err != nil {
				t.Fatal(err)
			}
			if waiting {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("fixture query did not acquire slot")
			}
			time.Sleep(20 * time.Millisecond)
		}
		if _, err := run("SELECT 1", policy); err == nil || !strings.Contains(err.Error(), "并发") {
			t.Fatalf("concurrent query admitted: %v", err)
		}
	})
	t.Run("released_after_error", func(t *testing.T) {
		if _, err := run("SELECT id FROM "+table+" WHERE id=1", policy); err != nil {
			t.Fatal(err)
		}
		var leaked int
		if err := admin.QueryRow("SELECT count(*) FROM pg_stat_activity WHERE usename='yearning_query' AND state LIKE 'idle in transaction%'").Scan(&leaked); err != nil || leaked != 0 {
			t.Fatalf("transaction leak=%d err=%v", leaked, err)
		}
	})
}
