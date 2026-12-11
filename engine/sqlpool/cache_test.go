package sqlpool

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type lifecycleConnector struct{ closed *atomic.Int32 }

func (c lifecycleConnector) Connect(context.Context) (driver.Conn, error) {
	return lifecycleConn{c.closed}, nil
}
func (c lifecycleConnector) Driver() driver.Driver { return lifecycleDriver{c.closed} }

type lifecycleDriver struct{ closed *atomic.Int32 }

func (d lifecycleDriver) Open(string) (driver.Conn, error) { return lifecycleConn{d.closed}, nil }

type lifecycleConn struct{ closed *atomic.Int32 }

func (c lifecycleConn) Close() error                        { c.closed.Add(1); return nil }
func (c lifecycleConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("unused") }
func (c lifecycleConn) Begin() (driver.Tx, error)           { return nil, errors.New("unused") }

func lifecycleCache(t *testing.T) (*execPoolCache, func() (*sql.DB, error), *atomic.Int32) {
	t.Helper()
	cache := &execPoolCache{entries: make(map[string]*execPoolEntry)}
	closed := &atomic.Int32{}
	t.Cleanup(func() {
		for _, entry := range cache.entries {
			entry.db.Close()
		}
	})
	return cache, func() (*sql.DB, error) { return sql.OpenDB(lifecycleConnector{closed}), nil }, closed
}

func TestExecPoolCacheBoundsCredentialRotation(t *testing.T) {
	cache, open, closed := lifecycleCache(t)
	for i := range 100 {
		lease, err := cache.acquire(context.Background(), fmt.Sprint(i), open)
		if err != nil {
			t.Fatal(err)
		}
		if err := lease.Ping(); err != nil {
			t.Fatal(err)
		}
		lease.Close()
		lease.Close() // Closing one lease twice must never release someone else's reference.
	}
	if len(cache.entries) != maxExecPools || closed.Load() != 100-maxExecPools {
		t.Fatalf("rotation retained %d pools and closed %d; want %d and %d", len(cache.entries), closed.Load(), maxExecPools, 100-maxExecPools)
	}
}

func TestExecPoolCacheNeverEvictsActiveLease(t *testing.T) {
	cache, open, closed := lifecycleCache(t)
	held := make([]*pooledDB, maxExecPools)
	for i := range held {
		var err error
		held[i], err = cache.acquire(context.Background(), fmt.Sprint(i), open)
		if err != nil {
			t.Fatal(err)
		}
		if err := held[i].Ping(); err != nil {
			t.Fatal(err)
		}
	}
	if lease, err := cache.acquire(context.Background(), "overflow", open); err == nil || lease != nil {
		t.Fatal("all-active cache must reject new configuration, not evict an in-flight operation")
	}
	for _, lease := range held {
		if err := lease.Ping(); err != nil {
			t.Fatal("active pool was closed", err)
		}
	}
	if closed.Load() != 0 {
		t.Fatal("an active connection was evicted")
	}
	held[0].Close()
	replacement, err := cache.acquire(context.Background(), "replacement", open)
	if err != nil {
		t.Fatal(err)
	}
	replacement.Close()
	if closed.Load() != 1 {
		t.Fatal("released entry was not reclaimed")
	}
	for _, lease := range held {
		lease.Close()
	}
}

func TestExecPoolAdmissionBoundsPendingConnections(t *testing.T) {
	cache, open, _ := lifecycleCache(t)
	gate := make(chan struct{})
	var entered, workers sync.WaitGroup
	var opens atomic.Int32
	entered.Add(maxExecPools)
	for i := range maxExecPools {
		workers.Go(func() {
			lease, err := cache.acquire(context.Background(), fmt.Sprint(i), func() (*sql.DB, error) {
				opens.Add(1)
				entered.Done()
				<-gate
				return open()
			})
			if err != nil {
				t.Error("reserved pool creation failed", err)
				return
			}
			lease.Close()
		})
	}
	entered.Wait()
	lease, err := cache.acquire(context.Background(), "overflow", func() (*sql.DB, error) {
		opens.Add(1)
		return open()
	})
	if lease != nil {
		lease.Close()
	}
	close(gate)
	workers.Wait()
	if err == nil || opens.Load() != maxExecPools {
		t.Fatalf("pending connection admission opened %d pools; want %d with overflow rejected", opens.Load(), maxExecPools)
	}
}

func TestExecPoolConcurrentReuseDuringRotation(t *testing.T) {
	cache, open, _ := lifecycleCache(t)
	shared, err := cache.acquire(context.Background(), "shared", open)
	if err != nil {
		t.Fatal(err)
	}
	defer shared.Close()
	var workers sync.WaitGroup
	for worker := range 32 {
		workers.Go(func() {
			for i := range 20 {
				lease, err := cache.acquire(context.Background(), "shared", open)
				if err != nil {
					t.Error(err)
					return
				}
				if lease.DB != shared.DB {
					t.Error("active shared pool changed")
				}
				if err := lease.Ping(); err != nil {
					t.Error(err)
				}
				lease.Close()
				rotated, err := cache.acquire(context.Background(), fmt.Sprintf("rotate-%d-%d", worker, i), open)
				if err != nil {
					t.Error(err)
					return
				}
				rotated.Close()
			}
		})
	}
	workers.Wait()
	if err := shared.Ping(); err != nil {
		t.Fatal("shared active connection closed by concurrent rotation", err)
	}
	if len(cache.entries) > maxExecPools {
		t.Fatal("cache grew beyond its cap")
	}
}

func TestExecPoolExpiresIdleEntryAndHandlesOpenFailure(t *testing.T) {
	cache, open, closed := lifecycleCache(t)
	lease, err := cache.acquire(context.Background(), "idle", open)
	if err != nil {
		t.Fatal(err)
	}
	if err := lease.Ping(); err != nil {
		t.Fatal(err)
	}
	lease.Close()
	cache.entries["idle"].lastUsed = time.Now().Add(-2 * execPoolIdleTTL)
	next, err := cache.acquire(context.Background(), "new", open)
	if err != nil {
		t.Fatal(err)
	}
	next.Close()
	if _, ok := cache.entries["idle"]; ok || closed.Load() != 1 {
		t.Fatal("idle entry retained certificate/connection state")
	}
	failure := errors.New("open failure")
	if lease, err := cache.acquire(context.Background(), "failed", func() (*sql.DB, error) { return nil, failure }); !errors.Is(err, failure) || lease != nil {
		t.Fatal("factory failure was ignored")
	}
}

func TestBorrowerCanAcquireObserverWhileOtherSessionsAreHeld(t *testing.T) {
	cache, open, _ := lifecycleCache(t)
	lease, err := cache.acquire(t.Context(), "shared-read", open)
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	var held []*sql.Conn
	defer func() {
		for _, c := range held {
			c.Close()
		}
	}()
	for range 4 {
		c, err := lease.Conn(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, c)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	observer, err := lease.Conn(ctx)
	if err != nil {
		t.Fatal("query sessions deadlocked observer acquisition", err)
	}
	observer.Close()
}
