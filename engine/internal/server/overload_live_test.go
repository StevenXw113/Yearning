package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"engine/api"
	"engine/governance"
	"engine/sqlpool"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPV008LockWaitCancellationUnderReadLoadLive(t *testing.T) {
	db, src, rules := pgFixture(t)
	name := fmt.Sprintf("app.pv008_lock_%d", time.Now().UnixNano())
	pgExecSQL(t, db, "CREATE TABLE "+name+"(id int PRIMARY KEY,v int); ALTER TABLE "+name+" OWNER TO yearning_change; INSERT INTO "+name+" VALUES(1,0)")
	defer db.ExecContext(context.Background(), "DROP TABLE "+name)
	request := pgRequest(t, "UPDATE "+name+" SET v=v+1 WHERE id=1", 1, src, rules)
	lock, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback()
	if _, err = lock.ExecContext(t.Context(), "UPDATE "+name+" SET v=0 WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	engine := NewEngine()
	var readers sync.WaitGroup
	for i := range 20 {
		readers.Go(func() {
			_, _ = engine.Read(t.Context(), &api.ReadRequest{Version: 1, Actor: fmt.Sprint("lock-reader-", i), Source: src, RuleSet: rules, Schema: "app", SQL: "SELECT id,v FROM " + name + " WHERE id=1", Limit: 1})
		})
	}
	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	start := time.Now()
	rep, err := engine.Exec(ctx, request)
	cancel()
	if err == nil && (rep == nil || rep.Ok || rep.ExecutionState == "succeeded") {
		t.Fatal("lock-wait cancellation reported successful mutation")
	}
	if time.Since(start) > 5*time.Second {
		t.Fatal("cancelled lock wait did not terminate within its bound")
	}
	readers.Wait()
	if err = lock.Rollback(); err != nil {
		t.Fatal(err)
	}
	var value int
	if err = db.QueryRowContext(t.Context(), "SELECT v FROM "+name+" WHERE id=1").Scan(&value); err != nil || value != 0 {
		t.Fatal("cancelled mutation changed target")
	}
	if !strings.Contains(governance.Default.Render(), "engine_admission_active 0\n") {
		t.Fatal("lock cancellation leaked admission")
	}
	state := "unknown"
	if rep != nil {
		state = rep.ExecutionState
	}
	t.Logf("20 concurrent reads plus real PostgreSQL row-lock wait; cancelled after %s; target unchanged; result=%s", time.Since(start), state)
}

func TestPV008HTTPOverloadAndResultsLive(t *testing.T) {
	db, src, rules := pgFixture(t)
	previousGate, previousSockets := governance.Default, governance.Sockets
	limits := governance.Defaults()
	limits.Global, limits.Reads, limits.Reviews, limits.Changes = 6, 4, 1, 1
	limits.Queue, limits.QueuePerUser, limits.WaitMillis = 4, 2, 200
	limits.PerGroup, limits.PerSource = 6, 6
	governance.Configure(limits)
	defer func() {
		sqlpool.TrimIdle()
		governance.Sockets.CloseAll()
		governance.Default, governance.Sockets = previousGate, previousSockets
	}()
	name := fmt.Sprintf("app.pv008_http_%d", time.Now().UnixNano())
	if _, err := db.ExecContext(t.Context(), "CREATE TABLE "+name+"(id int PRIMARY KEY,note text); ALTER TABLE "+name+" OWNER TO yearning_change; INSERT INTO "+name+" SELECT n,repeat('x',1048576) FROM generate_series(1,24) AS n; ANALYZE "+name); err != nil {
		t.Fatal(err)
	}
	defer db.ExecContext(context.Background(), "DROP TABLE "+name)
	rules.PostgresMaxResultBytes, rules.PostgresMaxIntermediateBytes = 40<<20, 40<<20
	engine := NewEngine()
	srv := httptest.NewUnstartedServer(NewHandler(engine, "pv008-local-test"))
	srv.Config.ReadTimeout, srv.Config.WriteTimeout = 2*time.Second, 90*time.Second
	srv.Start()
	defer srv.Close()
	client := &http.Client{Timeout: 20 * time.Second}
	defer client.CloseIdleConnections()
	address := strings.TrimPrefix(srv.URL, "http://")
	var held []net.Conn
	closeHeld := func() {
		for _, c := range held {
			c.Close()
		}
		held = nil
	}
	defer closeHeld()
	probe := func(path string) int {
		t.Helper()
		r, _ := http.NewRequest("GET", srv.URL+path, nil)
		r.Header.Set("Authorization", "Bearer pv008-local-test")
		rep, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, rep.Body)
		rep.Body.Close()
		return rep.StatusCode
	}
	beforeG := runtime.NumGoroutine()
	for _, mode := range []string{"slow-upload", "slow-response"} {
		t.Run(mode, func(t *testing.T) {
			for i := 0; i < governance.HandlerLimit(); i++ {
				c, err := net.DialTimeout("tcp", address, time.Second)
				if err != nil {
					t.Fatal(err)
				}
				held = append(held, c)
				c.SetDeadline(time.Now().Add(2 * time.Minute))
				if mode == "slow-upload" {
					fmt.Fprint(c, "POST /v1/read HTTP/1.1\r\nHost: local\r\nAuthorization: Bearer pv008-local-test\r\nContent-Length: 1000\r\nConnection: close\r\n\r\n{")
				} else {
					req := api.ReadRequest{Version: 1, Actor: fmt.Sprint("slow-", i), Source: src, RuleSet: rules, Schema: "app", SQL: "SELECT id,note FROM " + name + " WHERE id<=8", Limit: 8}
					body, _ := json.Marshal(req)
					fmt.Fprintf(c, "POST /v1/read HTTP/1.1\r\nHost: local\r\nAuthorization: Bearer pv008-local-test\r\nContent-Length: %d\r\nConnection: close\r\n\r\n", len(body))
					if _, err = c.Write(body); err != nil {
						t.Fatal(err)
					}
					rep, err := http.ReadResponse(bufio.NewReader(c), nil)
					if err != nil || rep.StatusCode != 200 {
						t.Fatalf("slow response failed: %v", err)
					}
					// Do not consume the body: the real TCP send buffer must fill.
				}
			}
			time.Sleep(150 * time.Millisecond)
			if got := probe("/v1/engines"); got != 429 {
				t.Fatalf("full %s accepted N+1: %d", mode, got)
			}
			if got := probe("/healthz"); got != 200 {
				t.Fatal("health unavailable during overload")
			}
			var mem runtime.MemStats
			runtime.ReadMemStats(&mem)
			var sessions int
			if err := db.QueryRowContext(t.Context(), "SELECT count(*) FROM pg_stat_activity WHERE application_name='yearning'").Scan(&sessions); err != nil {
				t.Fatal(err)
			}
			if sessions > 16 {
				t.Fatalf("source session budget exceeded: %d", sessions)
			}
			rss, _ := os.ReadFile("/proc/self/status")
			resident := "unavailable on this host"
			for _, line := range strings.Split(string(rss), "\n") {
				if strings.HasPrefix(line, "VmRSS:") {
					resident = line
				}
			}
			t.Logf("mode=%s N+1=429 source_sessions=%d heap_mib=%d goroutines=%d rss=%s", mode, sessions, mem.HeapAlloc>>20, runtime.NumGoroutine(), resident)
			if mode == "slow-upload" {
				time.Sleep(2100 * time.Millisecond)
				if probe("/v1/engines") != 200 {
					t.Fatal("read timeout failed to return upload capacity")
				}
			}
			closeHeld()
			deadline := time.Now().Add(10 * time.Second)
			for probe("/v1/engines") != 200 && time.Now().Before(deadline) {
				time.Sleep(50 * time.Millisecond)
			}
			if probe("/v1/engines") != 200 {
				t.Fatal("disconnected clients leaked HTTP slots")
			}
		})
	}
	t.Run("oversized result returns no partial data", func(t *testing.T) {
		req := api.ReadRequest{Version: 1, Actor: "large-result", Source: src, RuleSet: rules, Schema: "app", SQL: "SELECT id,note FROM " + name + " WHERE id<=24", Limit: 24}
		body, _ := json.Marshal(req)
		r, _ := http.NewRequest("POST", srv.URL+"/v1/read", bytes.NewReader(body))
		r.Header.Set("Authorization", "Bearer pv008-local-test")
		rep, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer rep.Body.Close()
		var result api.ReadReply
		if err = json.NewDecoder(rep.Body).Decode(&result); err != nil {
			t.Fatal(err)
		}
		if result.Ok || len(result.Results) != 0 || !strings.Contains(result.Error, "20 MiB") {
			t.Fatalf("result budget bypassed: ok=%v partial=%d error=%s", result.Ok, len(result.Results), result.Error)
		}
	})
	sqlpool.TrimIdle()
	deadline := time.Now().Add(5 * time.Second)
	for runtime.NumGoroutine() > beforeG+12 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if runtime.NumGoroutine() > beforeG+12 {
		t.Fatal("completed overload left goroutines accumulating")
	}
	if !strings.Contains(governance.Default.Render(), "engine_admission_active 0\n") {
		t.Fatal("overload leaked source admission")
	}
	t.Log(governance.Default.Render())
}
