package server

import (
	"context"
	"database/sql"
	"engine/api"
	"engine/governance"
	"engine/sqlpool"
	"errors"
	"fmt"
	mysql "github.com/go-sql-driver/mysql"
	"net"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestPV008PostgresSocketBudgetLive(t *testing.T) {
	src := nativeTestSource(t, "postgres")
	admin, err := sql.Open("pgx", os.Getenv("YEARNING_NATIVE_POSTGRES_DSN"))
	if err != nil {
		t.Fatal("open observation connection")
	}
	defer admin.Close()
	var max int
	if err = admin.QueryRowContext(t.Context(), "SHOW max_connections").Scan(&max); err != nil || max != 40 {
		t.Fatalf("capacity validation requires original max_connections=40, got %d", max)
	}
	sqlpool.TrimIdle()
	var workers sync.WaitGroup
	var admitted, rejected, failures atomic.Int32
	gate := make(chan struct{})
	connections := make(chan *sql.Conn, 64)
	leases := make(chan *sqlpool.Lease, 64)
	for i := range 64 {
		workers.Go(func() {
			<-gate
			pool, err := connectPostgreSQL(t.Context(), src, fmt.Sprintf("pv008_%d", i))
			if err != nil {
				if errors.Is(err, governance.ErrBusy) {
					rejected.Add(1)
				} else {
					failures.Add(1)
				}
				return
			}
			conn, err := pool.Conn(t.Context())
			if err != nil {
				pool.Close()
				if errors.Is(err, governance.ErrBusy) {
					rejected.Add(1)
				} else {
					failures.Add(1)
				}
				return
			}
			admitted.Add(1)
			connections <- conn
			leases <- pool
		})
	}
	close(gate)
	workers.Wait()
	close(connections)
	close(leases)
	defer func() {
		for c := range connections {
			c.Close()
		}
		for p := range leases {
			p.Close()
		}
		sqlpool.TrimIdle()
	}()
	if admitted.Load() > 16 || admitted.Load() == 0 || rejected.Load() == 0 || failures.Load() != 0 {
		t.Fatalf("socket cap admitted=%d rejected=%d unexpected=%d", admitted.Load(), rejected.Load(), failures.Load())
	}
	var physical int
	if err = admin.QueryRowContext(t.Context(), "SELECT count(*) FROM pg_stat_activity WHERE application_name='yearning'").Scan(&physical); err != nil {
		t.Fatal("observe physical sessions")
	}
	if physical >= max {
		t.Fatal("target database capacity exhausted")
	}
	t.Logf("max_connections=%d held=%d controlled_rejections=%d target_yearning_sessions=%d", max, admitted.Load(), rejected.Load(), physical)
}

func TestPV008MySQLProbePreservesPoolLive(t *testing.T) {
	src := nativeTestSource(t, "mysql")
	e := NewEngine()
	for range 2 {
		for _, operation := range []api.SourceOperation{api.SourceTest, api.SourceDatabases} {
			rep := e.Source(t.Context(), &api.SourceRequest{Version: 1, Source: src, Actor: "pv008-probe", Operation: operation})
			if !rep.Ok {
				t.Fatalf("probe must release its lease without closing the metadata pool: %s: %s", operation, rep.Error)
			}
		}
	}
}

func TestPV008OSCCapacityLive(t *testing.T) {
	dsn := os.Getenv("YEARNING_OSC_TEST_DSN")
	if dsn == "" {
		t.Skip("set YEARNING_OSC_TEST_DSN for isolated MySQL OSC capacity validation")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal("invalid OSC test connection")
	}
	cfg.DBName = ""
	cfg.MultiStatements = false
	admin, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal("open fixture administrator")
	}
	defer admin.Close()
	name := fmt.Sprintf("pv008_%x", time.Now().UnixNano())
	if _, err = admin.ExecContext(t.Context(), "CREATE DATABASE `"+name+"`"); err != nil {
		t.Fatal("create isolated OSC database")
	}
	defer func() {
		if _, err := admin.Exec("DROP DATABASE `" + name + "`"); err != nil {
			t.Error("cleanup isolated OSC database")
		}
	}()
	if _, err = admin.ExecContext(t.Context(), "CREATE TABLE `"+name+"`.fixture(id bigint PRIMARY KEY,v int) ENGINE=InnoDB"); err != nil {
		t.Fatal("create isolated OSC table")
	}
	if _, err = admin.ExecContext(t.Context(), "INSERT INTO `"+name+"`.fixture VALUES(1,1),(2,2)"); err != nil {
		t.Fatal("seed isolated OSC table")
	}
	cfg.DBName = name
	e := NewEngine()
	if err = e.ConfigureOSC(t.Context(), cfg.FormatDSN(), strings.Repeat("ab", 32)); err != nil {
		t.Fatal("configure isolated durable OSC manager")
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := e.Shutdown(ctx); err != nil {
			t.Error("OSC did not shut down")
		}
	}()
	host, port, _ := net.SplitHostPort(cfg.Addr)
	p, _ := strconv.Atoi(port)
	src := &api.DataSource{Kind: "mysql", SourceID: name, Ip: host, Port: int32(p), Username: cfg.User, Password: cfg.Passwd}
	req := &api.OSCRequest{Version: 1, Operation: "start", JobID: name, Actor: "pv008-osc", Options: "--skip-port-validation", Execution: &api.ExecRequest{Order: &api.Order{WorkId: name, SourceId: name, DataBase: name, Type: 0, Sql: "ALTER TABLE fixture ADD COLUMN added int NULL"}, Source: src, RuleSet: &api.AuditRole{}}}
	started := e.OSC(t.Context(), req)
	if !started.Ok || started.State != "running" {
		t.Fatalf("OSC failed to start: %s", started.Error)
	}
	if !strings.Contains(governance.Default.Render(), "engine_admission_active_change 1\n") {
		t.Fatal("OSC response released its change slot")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
	blocked, err := e.Exec(ctx, &api.ExecRequest{Actor: "pv008-native", Source: src, RuleSet: &api.AuditRole{}, Order: &api.Order{Sql: "INSERT INTO fixture VALUES(3,3)", DataBase: name, Type: 1}})
	cancel()
	if err != nil || blocked.ExecutionState != "not_started" {
		t.Fatal("native execution overlapped background OSC")
	}
	cancelled := e.OSC(t.Context(), &api.OSCRequest{Version: 1, JobID: name, Operation: "cancel"})
	if !cancelled.Ok {
		t.Fatal("could not cancel OSC while capacity was occupied")
	}
	deadline := time.Now().Add(45 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(governance.Default.Render(), "engine_admission_active_change 0\n") {
			var count int
			if err := admin.QueryRow("SELECT count(*) FROM `" + name + "`.fixture WHERE id=3").Scan(&count); err != nil || count != 0 {
				t.Fatal("rejected native statement reached target")
			}
			t.Log("OSC held capacity across its start response; cancel remained available; native N+1 stayed not_started; capacity returned after worker exit")
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("OSC cancellation leaked change capacity")
}

func TestPV008PostgresReadLoadLive(t *testing.T) {
	db, src, rules := pgFixture(t)
	var maximum int
	if err := db.QueryRowContext(t.Context(), "SHOW max_connections").Scan(&maximum); err != nil || maximum != 40 {
		t.Fatalf("capacity validation requires max_connections=40, got %d", maximum)
	}
	table := fmt.Sprintf("app.pv008_read_probe_%d", time.Now().UnixNano())
	if _, err := db.ExecContext(t.Context(), "CREATE TABLE "+table+"(id integer PRIMARY KEY); ALTER TABLE "+table+" OWNER TO yearning_change; INSERT INTO "+table+" VALUES(1)"); err != nil {
		t.Fatal("prepare isolated read table")
	}
	defer func() { _, _ = db.ExecContext(context.Background(), "DROP TABLE "+table) }()
	engine := NewEngine()
	for _, clients := range []int{10, 50, 100, 200} {
		t.Run(fmt.Sprint(clients), func(t *testing.T) {
			var workers sync.WaitGroup
			var success, busy, other atomic.Int32
			latency := make(chan time.Duration, clients)
			gate := make(chan struct{})
			for i := range clients {
				workers.Go(func() {
					<-gate
					start := time.Now()
					source := *src
					source.SourceID = fmt.Sprintf("pv008-alias-%d", i%8)
					rep, err := engine.Read(t.Context(), &api.ReadRequest{Version: 1, Actor: fmt.Sprintf("pv008-user-%d", i), Source: &source, RuleSet: rules, SQL: "SELECT id FROM " + table + " WHERE id=1", Schema: "app", Limit: 10})
					latency <- time.Since(start)
					if err != nil {
						other.Add(1)
						return
					}
					if rep.Ok {
						success.Add(1)
					} else if strings.Contains(rep.Error, governance.ErrBusy.Error()) {
						busy.Add(1)
					} else {
						other.Add(1)
						t.Logf("unexpected query failure: %s", rep.Error)
					}
				})
			}

			close(gate)
			workers.Wait()
			close(latency)
			var samples []time.Duration
			for d := range latency {
				samples = append(samples, d)
			}
			sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
			if other.Load() != 0 || success.Load() == 0 {
				t.Fatalf("clients=%d succeeded=%d busy=%d unexpected=%d", clients, success.Load(), busy.Load(), other.Load())
			}
			t.Logf("clients=%d succeeded=%d busy=%d p95=%s p99=%s", clients, success.Load(), busy.Load(), samples[(len(samples)-1)*95/100], samples[(len(samples)-1)*99/100])
		})
	}
	// Every completed query must return task capacity, including overload cases.
	if !strings.Contains(governance.Default.Render(), "engine_admission_active 0\n") {
		t.Fatal("completed workload leaked admission capacity")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	rep, err := engine.Read(ctx, &api.ReadRequest{Version: 1, Actor: "cancelled", Source: src, RuleSet: rules, SQL: "SELECT 1", Schema: "app"})
	if err == nil && rep.Ok {
		t.Fatal("cancelled query ran")
	}
}
