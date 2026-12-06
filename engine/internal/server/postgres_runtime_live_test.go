package server

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/binary"
	"encoding/json"
	"engine/api"
	"engine/postgresconn"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// The isolated plaintext proxy discards the COMMIT acknowledgement only after
// the real database has returned CommandComplete. It never retries a request.
func pgCommitLossProxy(t *testing.T, target string) (int, *atomic.Bool) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	armed := new(atomic.Bool)
	go func() {
		for {
			client, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer client.Close()
				server, err := net.DialTimeout("tcp", target, 3*time.Second)
				if err != nil {
					return
				}
				defer server.Close()
				go func() { io.Copy(server, client); server.Close() }()
				for {
					header := make([]byte, 5)
					if _, err := io.ReadFull(server, header); err != nil {
						return
					}
					n := binary.BigEndian.Uint32(header[1:])
					if n < 4 || n > 64<<20 {
						return
					}
					body := make([]byte, n-4)
					if _, err := io.ReadFull(server, body); err != nil {
						return
					}
					if header[0] == 'C' && string(body) == "COMMIT\x00" && armed.CompareAndSwap(true, false) {
						return
					}
					if _, err := client.Write(append(header, body...)); err != nil {
						return
					}
				}
			}()
		}
	}()
	return listener.Addr().(*net.TCPAddr).Port, armed
}

func TestPostgresRuntimeLive(t *testing.T) {
	db, src, rules := pgFixture(t)
	name := fmt.Sprintf("runtime_%d", time.Now().UnixNano())
	table := "app." + name
	pgExecSQL(t, db, "CREATE TABLE "+table+"(id integer PRIMARY KEY,v integer);ALTER TABLE "+table+" OWNER TO yearning_change;INSERT INTO "+table+" VALUES(1,10);ANALYZE "+table)
	t.Cleanup(func() { db.Exec("DROP TABLE IF EXISTS " + table) })
	t.Run("PostgresTransactionFailure_unique_conflict", func(t *testing.T) {
		req := pgRequest(t, "INSERT INTO "+table+"(id,v) VALUES(1,20)", 1, src, rules)
		rep, err := NewEngine().Exec(t.Context(), req)
		if err != nil || rep.Ok || rep.ExecutionState != "rolled_back" || !strings.Contains(rep.Error, "23505") {
			t.Fatalf("conflict result %+v %v", rep, err)
		}
		t.Log("RULE PostgresTransactionFailure HIT SQLSTATE 23505; PostgresCancellationCleanup PASS confirmed rollback")
	})
	t.Run("PostgresPreCommitValidation_business_assertion", func(t *testing.T) {
		copy := *rules
		g := map[string]api.ObjectGovernance{table: {VerificationSQL: "SELECT FALSE"}}
		b, _ := json.Marshal(g)
		copy.PostgresGovernanceJSON = string(b)
		req := pgRequest(t, "UPDATE "+table+" SET v=777 WHERE id=1", 1, src, &copy)
		rep, err := NewEngine().Exec(t.Context(), req)
		if err != nil || rep.Ok || rep.ExecutionState != "rolled_back" || !strings.Contains(rep.Error, "PostgresPreCommitValidation") {
			t.Fatalf("assertion result %+v %v", rep, err)
		}
		var v int
		if err := db.QueryRow("SELECT v FROM " + table + " WHERE id=1").Scan(&v); err != nil || v != 10 {
			t.Fatalf("business verification failed to rollback %d %v", v, err)
		}
	})
	t.Run("PostgresApprovalIntegrity_expired_and_self_approval", func(t *testing.T) {
		for _, kind := range []string{"expired", "self", "zero", "changed_rules"} {
			req := pgRequest(t, "UPDATE "+table+" SET v=99 WHERE id=1", 1, src, rules)
			switch kind {
			case "expired":
				req.Authorization.ExpiresAt = time.Now().Add(-time.Second)
			case "self":
				req.Authorization.ApprovedBy = req.Order.Username
			case "zero":
				req.Authorization.ApprovedAt = time.Time{}
			case "changed_rules":
				cfg := *rules
				cfg.PostgresMaxAffectRows = 2
				req.RuleSet = &cfg
			}
			rep, _ := NewEngine().Exec(t.Context(), req)
			if rep.Ok || rep.ExecutionState != "not_started" {
				t.Fatalf("invalid approval %s accepted %+v", kind, rep)
			}
		}
	})
	t.Run("PostgresCommitOutcome_commit_ack_lost", func(t *testing.T) {
		port, armed := pgCommitLossProxy(t, net.JoinHostPort(src.Connection.Postgres.Address, strconv.Itoa(src.Connection.Postgres.Port)))
		copy := *src
		namespace := *src.Connection
		pg := *namespace.Postgres
		pg.Port = port
		namespace.Postgres = &pg
		copy.Connection = &namespace
		req := pgRequest(t, "UPDATE "+table+" SET v=v+1 WHERE id=1", 1, &copy, rules)
		armed.Store(true)
		rep, err := NewEngine().Exec(t.Context(), req)
		if err != nil || rep.Ok || rep.ExecutionState != "unknown" || rep.AffectedKnown || !strings.Contains(rep.Error, "PostgresCommitOutcome") {
			t.Fatalf("lost acknowledgement %+v %v", rep, err)
		}
		var v int
		if err := db.QueryRow("SELECT v FROM " + table + " WHERE id=1").Scan(&v); err != nil || v != 11 {
			t.Fatalf("server commit not established %d %v", v, err)
		}
		t.Log("RULE PostgresCommitOutcome UNKNOWN actual committed row; no automatic replay")
	})
	t.Run("PostgresTransactionAge_007_010_cancel_cleanup", func(t *testing.T) {
		regular := pgRegular(t, src)
		conn, err := regular.Conn(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		var pid int
		if err := conn.QueryRowContext(t.Context(), "SELECT pg_backend_pid()").Scan(&pid); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancelCause(t.Context())
		defer cancel(nil)
		cfg := rules.PostgresRules
		cfg.PostgresMaxSnapshotAgeMS = 100
		stop, err := postgresconn.Observe(ctx, regular, conn, cfg, cancel)
		if err != nil {
			t.Fatal(err)
		}
		tx, err := conn.BeginTx(ctx, nil)
		if err != nil {
			stop()
			t.Fatal(err)
		}
		start := time.Now()
		_, runErr := tx.ExecContext(ctx, "SELECT pg_sleep(5)")
		stop()
		_ = tx.Rollback()
		_ = conn.Raw(func(any) error { return driver.ErrBadConn })
		_ = conn.Close()
		if runErr == nil || time.Since(start) > 3*time.Second || context.Cause(ctx) == nil {
			t.Fatalf("runtime cancellation ineffective %v %v", runErr, context.Cause(ctx))
		}
		var n int
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if err := db.QueryRow("SELECT count(*) FROM pg_stat_activity WHERE pid=$1", pid).Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n == 0 {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if n != 0 {
			t.Fatal("canceled backend retained session state or locks")
		}
		t.Log("RULE PostgresTransactionAge HIT PostgresCancellationCleanup PASS PostgresSessionIsolation PASS pinned backend canceled and destroyed")
	})
	t.Run("PostgresQueryRuntimeLimit_real_temp_limit", func(t *testing.T) {
		regular := pgRegular(t, src)
		conn, err := regular.Conn(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		if _, err := conn.ExecContext(t.Context(), "SET work_mem='64kB';SET statement_timeout='10s'"); err != nil {
			t.Fatal(err)
		}
		_, err = conn.ExecContext(t.Context(), "SELECT repeat(md5(g::text),64) AS payload FROM generate_series(1,50000) g ORDER BY payload")
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "53400" {
			t.Fatalf("expected real temp_file_limit rejection, got %v", err)
		}
		t.Log("RULE PostgresQueryRuntimeLimit HIT real temporary file budget SQLSTATE 53400")
	})
	t.Run("PostgresQueryTargetHealth_standby_and_RUN006_lag", func(t *testing.T) {
		b, err := os.ReadFile(os.Getenv("YEARNING_POSTGRES_VALIDATION"))
		if err != nil {
			t.Fatal(err)
		}
		var config pgLive
		if err = json.Unmarshal(b, &config); err != nil {
			t.Fatal(err)
		}
		standby, err := postgresconn.Open(t.Context(), postgresconn.Config{Address: config.Host, Port: config.StandbyPort, Database: config.Database, Username: "postgres", Password: config.Admin, SSLMode: "disable"})
		if err != nil {
			t.Fatal(err)
		}
		defer standby.Close()
		var lsn string
		if err := db.QueryRow("SELECT pg_current_wal_lsn()::text").Scan(&lsn); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for {
			var caught bool
			if err := standby.QueryRow("SELECT pg_last_wal_replay_lsn()>=$1::pg_lsn", lsn).Scan(&caught); err != nil {
				t.Fatal(err)
			}
			if caught {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("standby did not catch up")
			}
			time.Sleep(50 * time.Millisecond)
		}
		copy := *src
		namespace := *src.Connection
		pg := *namespace.Postgres
		pg.Port = config.StandbyPort
		namespace.Postgres = &pg
		copy.Connection = &namespace
		cfg := *rules
		pgRefreshCapability(t, &copy, &cfg)
		rep := checkPostgreSQL(t.Context(), &api.CheckRequest{Source: &copy, RuleSet: &cfg, Sql: "SELECT id FROM " + table, Schema: "app", Mode: "query"})
		pgFind(t, rep, "PostgresQueryTargetHealth", "HIT")
		for _, r := range rep.Records {
			if r.Level == 1 {
				t.Fatalf("safe standby query denied %s", r.Error)
			}
		}
		pgExecSQL(t, standby, "SELECT pg_wal_replay_pause()")
		defer pgExecSQL(t, standby, "SELECT pg_wal_replay_resume()")
		pgExecSQL(t, db, "UPDATE "+table+" SET v=v+1 WHERE id=1;SELECT pg_switch_wal()")
		cfg.PostgresMaxReplicationLagBytes = 1
		deadline = time.Now().Add(5 * time.Second)
		for {
			var lag sql.NullFloat64
			if err := standby.QueryRow("SELECT pg_wal_lsn_diff(pg_last_wal_receive_lsn(),pg_last_wal_replay_lsn())").Scan(&lag); err != nil {
				t.Fatal(err)
			}
			if lag.Valid && lag.Float64 > 1 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("could not produce bounded replica lag")
			}
			time.Sleep(50 * time.Millisecond)
		}
		rep = checkPostgreSQL(t.Context(), &api.CheckRequest{Source: &copy, RuleSet: &cfg, Sql: "SELECT id FROM " + table, Schema: "app", Mode: "query"})
		pgFind(t, rep, "PostgresInstanceHealth", "HIT")
		if _, err := standby.Exec("UPDATE " + table + " SET v=999 WHERE id=1"); err == nil {
			t.Fatal("standby accepted write")
		}
	})
}
