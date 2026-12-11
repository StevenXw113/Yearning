package governance

import (
	"context"
	"engine/api"
	"errors"
	"io"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5"
)

func TestSharedControlNetworkPartitionLive(t *testing.T) {
	pgDSN := os.Getenv("YEARNING_NATIVE_POSTGRES_DSN")
	if pgDSN == "" {
		t.Skip("dedicated PostgreSQL required")
	}
	dsn, limits := sharedFixture(t)
	config, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var blocked atomic.Bool
	var peers sync.Map
	drop := func() { peers.Range(func(k, _ any) bool { _ = k.(net.Conn).Close(); return true }) }
	t.Cleanup(func() { blocked.Store(true); listener.Close(); drop() })
	go func() {
		for {
			client, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer client.Close()
				if blocked.Load() {
					return
				}
				upstream, err := net.DialTimeout("tcp", config.Addr, time.Second)
				if err != nil {
					return
				}
				defer upstream.Close()
				peers.Store(client, true)
				peers.Store(upstream, true)
				defer peers.Delete(client)
				defer peers.Delete(upstream)
				if blocked.Load() {
					return
				}
				go func() { _, _ = io.Copy(upstream, client); upstream.Close() }()
				_, _ = io.Copy(client, upstream)
			}()
		}
	}()
	proxied := *config
	proxied.Addr = listener.Addr().String()
	a, err := OpenShared(t.Context(), proxied.FormatDSN(), limits)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := OpenShared(t.Context(), dsn, limits)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	gateA, gateB := New(limits), New(limits)
	gateA.shared, gateB.shared = a, b
	source := &api.DataSource{SourceID: "partition-source", Ip: "127.0.0.1", Port: 5432}
	ctx, release, err := gateA.Acquire(t.Context(), source, "owner-a", Change)
	if err != nil {
		t.Fatal(err)
	}
	BeginChange(ctx)
	sockets := NewConnections(limits)
	sockets.shared = a
	pgConfig, err := pgx.ParseConfig(pgDSN)
	if err != nil {
		t.Fatal("invalid private PostgreSQL DSN")
	}
	pgConfig.RuntimeParams["application_name"] = "pv008-control-partition"
	pgConfig.DialFunc = sockets.DialContext
	conn, err := pgx.ConnectConfig(t.Context(), pgConfig)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())
	blocked.Store(true)
	drop()
	var one int
	if err = conn.QueryRow(t.Context(), "SELECT 1").Scan(&one); err != nil || one != 1 {
		t.Fatal("control partition incorrectly interrupted independently live source")
	}
	if _, _, err = gateB.Acquire(t.Context(), source, "replacement", Change); !errors.Is(err, ErrBusy) {
		t.Fatal("control partition released old writer exclusivity", err)
	}
	if _, _, err = gateA.Acquire(t.Context(), source, "partitioned", Read); err == nil {
		t.Fatal("partitioned owner admitted new source operation")
	}
	if err = conn.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	release() // Unknown completion must keep the request even if this update is lost.
	leases, err := b.Snapshot(t.Context())
	if err != nil || len(leases) != 2 {
		t.Fatalf("failed control writes reclaimed resources: %d, %v", len(leases), err)
	}
	blocked.Store(false)
	maintain, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); a.Maintain(maintain) }()
	defer func() { stop(); <-done }()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		leases, err = b.Snapshot(t.Context())
		if err == nil && len(leases) == 1 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err != nil || len(leases) != 1 || leases[0].Kind != "request" {
		t.Fatal("recovery must release only the socket whose Close was observed")
	}
	if _, _, err = gateB.Acquire(t.Context(), source, "replacement", Change); !errors.Is(err, ErrBusy) {
		t.Fatal("network recovery replayed unresolved change")
	}
	stop()
	<-done
	_ = a.Close()
	if err = b.Resolve(t.Context(), leases[0].ID, "old owner control pool stopped; PostgreSQL Close acknowledged; no mutation dispatched; target/temp/audit verified"); err != nil {
		t.Fatal(err)
	}
	t.Log("real TCP control partition: live PostgreSQL session retained; replacement fenced; known socket Close retried; unresolved write preserved")
}
