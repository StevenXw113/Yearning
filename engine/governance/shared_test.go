package governance

import (
	"bufio"
	"context"
	"database/sql"
	"engine/api"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5"
)

func TestSharedLimitsIncludeUnknownAndExcludeOtherResources(t *testing.T) {
	c := Defaults()
	l := resourceLease{ID: "new", Kind: "request", Group: "db", Source: "source", Actor: "second", Class: Change}
	leases := []resourceLease{{ID: "old", Kind: "request", Group: "db", Source: "alias", Actor: "first", Class: Change, State: "unknown"}}
	if fitsShared(c, l, leases) {
		t.Fatal("unknown change released source exclusivity")
	}
	l.Group = "other"
	if !fitsShared(c, l, leases) {
		t.Fatal("unrelated database blocked")
	}
	l.Source = "alias"
	if fitsShared(c, l, leases) {
		t.Fatal("source moved groups to evade exclusivity")
	}
	l.Kind = "socket"
	l.Group = "db"
	if !fitsShared(c, l, leases) {
		t.Fatal("request incorrectly counted as socket")
	}
	leases = nil
	for range c.GroupConnections {
		leases = append(leases, resourceLease{Kind: "socket", Group: "db", State: "held"})
	}
	if fitsShared(c, l, leases) {
		t.Fatal("group physical socket budget exceeded")
	}
}

func TestSharedOwnerProcessHelper(t *testing.T) {
	if os.Getenv("PV008_SHARED_CHILD") != "1" {
		return
	}
	c := Defaults()
	c.WaitMillis = 100
	s, err := OpenShared(t.Context(), os.Getenv("PV008_SHARED_CHILD_DSN"), c)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	b := NewConnections(c)
	b.shared = s
	address := os.Getenv("PV008_SHARED_CHILD_TARGET")
	host, port, _ := net.SplitHostPort(address)
	var p int
	fmt.Sscan(port, &p)
	g := New(c)
	g.shared = s
	ctx, release, err := g.Acquire(t.Context(), &api.DataSource{SourceID: "child", Ip: host, Port: int32(p)}, "child", Change)
	if err != nil {
		t.Fatal(err)
	}
	BeginChange(ctx)
	conn, err := b.DialContext(t.Context(), "tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintln(os.Stdout, "READY")
	_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
	_ = conn.Close()
	ConfirmChange(ctx)
	release()
}

func TestSharedOwnerNormalAndForcedExitLive(t *testing.T) {
	dsn, c := sharedFixture(t)
	observer, err := OpenShared(t.Context(), dsn, c)
	if err != nil {
		t.Fatal(err)
	}
	defer observer.Close()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	var connected atomic.Int32
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			connected.Add(1)
			go func() { defer connected.Add(-1); defer conn.Close(); _, _ = conn.Read(make([]byte, 1)) }()
		}
	}()
	for _, forced := range []bool{false, true} {
		t.Run(fmt.Sprint("forced=", forced), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestSharedOwnerProcessHelper$")
			cmd.Env = append(os.Environ(), "PV008_SHARED_CHILD=1", "PV008_SHARED_CHILD_DSN="+dsn, "PV008_SHARED_CHILD_TARGET="+listener.Addr().String())
			stdin, err := cmd.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			stdout, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err = cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if cmd.ProcessState == nil {
					cmd.Process.Kill()
					cmd.Wait()
				}
			}()
			scanner := bufio.NewScanner(stdout)
			ready := false
			for scanner.Scan() {
				if scanner.Text() == "READY" {
					ready = true
					break
				}
			}
			if !ready {
				t.Fatal("resource owner did not become ready")
			}
			if forced {
				if err = cmd.Process.Kill(); err != nil {
					t.Fatal(err)
				}
			} else {
				fmt.Fprintln(stdin, "stop")
			}
			err = cmd.Wait()
			if !forced && err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(5 * time.Second)
			for connected.Load() != 0 && time.Now().Before(deadline) {
				time.Sleep(20 * time.Millisecond)
			}
			if connected.Load() != 0 {
				t.Fatal("source session still connected after owner exit")
			}
			leases, err := observer.Snapshot(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if !forced && len(leases) != 0 {
				t.Fatal("normal exit leaked capacity")
			}
			if forced {
				if len(leases) != 2 {
					t.Fatalf("forced exit automatically reclaimed %d reservations", len(leases))
				}
				// Even a stale timestamp cannot authorize a replacement writer.
				if _, err = observer.db.Exec("UPDATE engine_resource_leases SET created_at=NOW()-INTERVAL 1 DAY"); err != nil {
					t.Fatal(err)
				}
				host, port, _ := net.SplitHostPort(listener.Addr().String())
				var p int
				fmt.Sscan(port, &p)
				g := New(c)
				g.shared = observer
				if _, _, err = g.Acquire(t.Context(), &api.DataSource{SourceID: "child", Ip: host, Port: int32(p)}, "replacement", Change); !errors.Is(err, ErrBusy) {
					t.Fatal("forced exit released source exclusivity")
				}
				for _, l := range leases {
					if err = observer.Resolve(t.Context(), l.ID, "child process exit observed; source TCP session count=0; no mutation dispatched; target/temp/audit verified"); err != nil {
						t.Fatal(err)
					}
				}
			}
		})
	}
}

func TestSharedPostgresConnectionsLive(t *testing.T) {
	pgDSN := os.Getenv("YEARNING_NATIVE_POSTGRES_DSN")
	if pgDSN == "" {
		t.Skip("dedicated PostgreSQL required")
	}
	dsn, c := sharedFixture(t)
	a, err := OpenShared(t.Context(), dsn, c)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := OpenShared(t.Context(), dsn, c)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	x, y := NewConnections(c), NewConnections(c)
	x.shared, y.shared = a, b
	cfg, err := pgx.ParseConfig(pgDSN)
	if err != nil {
		t.Fatal("invalid private PostgreSQL DSN")
	}
	admin, err := pgx.ConnectConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal("open PostgreSQL observer")
	}
	defer admin.Close(context.Background())
	var max int
	if err = admin.QueryRow(t.Context(), "SELECT current_setting('max_connections')::int").Scan(&max); err != nil || max != 40 {
		t.Fatalf("PostgreSQL must retain max_connections=40, got %d (query error: %v)", max, err)
	}
	app := "pv008_shared_" + randomID()
	var admitted, busy, failed atomic.Int32
	var workers sync.WaitGroup
	var held sync.Map
	for i := range 64 {
		workers.Go(func() {
			config := cfg.Copy()
			config.RuntimeParams["application_name"] = app
			owner := x
			if i%2 == 1 {
				owner = y
			}
			config.DialFunc = owner.DialContext
			conn, err := pgx.ConnectConfig(t.Context(), config)
			if err == nil {
				admitted.Add(1)
				held.Store(conn, true)
			} else if errors.Is(err, ErrBusy) {
				busy.Add(1)
			} else {
				failed.Add(1)
				t.Log("unexpected PostgreSQL connection failure", err)
			}
		})
	}
	workers.Wait()
	defer held.Range(func(k, v any) bool { k.(*pgx.Conn).Close(context.Background()); return true })
	var sessions int
	if err = admin.QueryRow(t.Context(), "SELECT count(*) FROM pg_stat_activity WHERE application_name=$1", app).Scan(&sessions); err != nil {
		t.Fatal(err)
	}
	if admitted.Load() != 16 || busy.Load() != 48 || failed.Load() != 0 || sessions != 16 {
		t.Fatalf("shared physical budget mismatch: held=%d busy=%d unexpected=%d source_sessions=%d", admitted.Load(), busy.Load(), failed.Load(), sessions)
	}
	t.Logf("two owners: max_connections=%d physical_sessions=%d admitted=%d rejected=%d", max, sessions, admitted.Load(), busy.Load())
}

func sharedFixture(t *testing.T) (string, Config) {
	t.Helper()
	dsn := os.Getenv("YEARNING_OSC_TEST_DSN")
	if dsn == "" {
		t.Skip("dedicated real MySQL control database required")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal("invalid private DSN")
	}
	cfg.DBName = ""
	cfg.MultiStatements = false
	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("pv008_shared_%d", time.Now().UnixNano())
	if _, err = db.Exec("CREATE DATABASE " + name); err != nil {
		db.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := db.Exec("DROP DATABASE " + name); err != nil {
			t.Error(err)
		}
		db.Close()
	})
	cfg.DBName = name
	c := Defaults()
	c.WaitMillis = 100
	return cfg.FormatDSN(), c
}

func TestSharedGovernanceCompetitionAndLossLive(t *testing.T) {
	dsn, c := sharedFixture(t)
	a, err := OpenShared(t.Context(), dsn, c)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := OpenShared(t.Context(), dsn, c)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	x, y := New(c), New(c)
	x.shared, y.shared = a, b
	source := &api.DataSource{SourceID: "one", Ip: "127.0.0.1", Port: 3306}
	ctx, release, err := x.Acquire(t.Context(), source, "first", Change)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = y.Acquire(t.Context(), source, "second", Change); !errors.Is(err, ErrBusy) {
		t.Fatal("second owner obtained same source", err)
	}
	BeginChange(ctx)
	release()
	leases, err := b.Snapshot(t.Context())
	if err != nil || len(leases) != 1 || leases[0].State != "unknown" {
		t.Fatal("ambiguous owner lost durable reservation", err)
	}
	if _, _, err = y.Acquire(t.Context(), source, "second", Change); !errors.Is(err, ErrBusy) {
		t.Fatal("unknown reservation did not fence new change")
	}
	if err = b.Resolve(t.Context(), leases[0].ID, "old owner stopped; source sessions=0; target, temporary tables and audit inspected"); err != nil {
		t.Fatal(err)
	}
	_, r, err := y.Acquire(t.Context(), source, "second", Change)
	if err != nil {
		t.Fatal(err)
	}
	r()
	var events int
	if err = b.db.QueryRow("SELECT COUNT(*) FROM engine_resource_events WHERE event='operator_resolved'").Scan(&events); err != nil || events != 1 {
		t.Fatal("resolution lost audit", err)
	}
	// Configuration divergence fails closed before any source operation.
	c.Connections++
	if mismatch, err := OpenShared(t.Context(), dsn, c); err == nil {
		mismatch.Close()
		t.Fatal("mismatched replica budget accepted")
	}
}

func TestSharedSocketBudgetAcrossOwnersLive(t *testing.T) {
	dsn, c := sharedFixture(t)
	a, err := OpenShared(t.Context(), dsn, c)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := OpenShared(t.Context(), dsn, c)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	x, y := NewConnections(c), NewConnections(c)
	x.shared, y.shared = a, b
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	var peers sync.Map
	defer peers.Range(func(k, v any) bool { k.(net.Conn).Close(); return true })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			peers.Store(conn, true)
		}
	}()
	var wg sync.WaitGroup
	var admitted, busy, failed atomic.Int32
	var held sync.Map
	for i := range 64 {
		wg.Go(func() {
			owner := x
			if i%2 == 1 {
				owner = y
			}
			conn, err := owner.DialContext(t.Context(), "tcp", listener.Addr().String())
			if err == nil {
				held.Store(conn, true)
				admitted.Add(1)
			} else if errors.Is(err, ErrBusy) {
				busy.Add(1)
			} else {
				failed.Add(1)
			}
		})
	}
	wg.Wait()
	if admitted.Load() != 16 || busy.Load() != 48 || failed.Load() != 0 {
		t.Fatalf("owners exceeded shared capacity: admitted=%d busy=%d failed=%d", admitted.Load(), busy.Load(), failed.Load())
	}
	held.Range(func(k, v any) bool { k.(net.Conn).Close(); return true })
	leases, err := a.Snapshot(t.Context())
	if err != nil || len(leases) != 0 {
		t.Fatal("socket Close leaked shared slots", err)
	}
	// Closing a dead owner's control pool does not authorize reclaiming its source.
	r, err := a.socket(t.Context(), "orphan")
	if err != nil {
		t.Fatal(err)
	}
	_ = a.Close()
	leases, err = b.Snapshot(t.Context())
	if err != nil || len(leases) != 1 {
		t.Fatal("lost owner was automatically reclaimed", err)
	}
	r() // Failed acknowledgement remains reserved; a live owner retries releases.
	leases, _ = b.Snapshot(t.Context())
	if len(leases) != 1 {
		t.Fatal("failed persistence discarded reservation")
	}
	if err = b.Resolve(context.Background(), leases[0].ID, "old process stopped and every source socket closed; target and audit reconciled"); err != nil {
		t.Fatal(err)
	}
}
