package governance

import (
	"context"
	"engine/api"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func source(id string, port int32) *api.DataSource {
	return &api.DataSource{SourceID: id, Ip: "db", Port: port, Kind: "mysql"}
}
func queued(t *testing.T, g *Governor, n int) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		g.mu.Lock()
		count := len(g.queue)
		g.mu.Unlock()
		if count == n {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("queue did not reach expected length")
}

func TestAdmissionSerializesAliasesAndSkipsBlockedSource(t *testing.T) {
	c := Defaults()
	c.PerUser = 8
	g := New(c)
	_, release, err := g.Acquire(t.Context(), source("one", 3306), "first", Change)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	blocked := make(chan error, 1)
	go func() {
		_, done, err := g.Acquire(ctx, source("alias", 3306), "second", Change)
		if done != nil {
			done()
		}
		blocked <- err
	}()
	queued(t, g, 1)
	_, other, err := g.Acquire(t.Context(), source("different", 3307), "third", Change)
	if err != nil {
		t.Fatal("blocked source starved unrelated source", err)
	}
	other()
	select {
	case <-blocked:
		t.Fatal("physical alias overlapped")
	default:
	}
	cancel()
	if !errors.Is(<-blocked, context.Canceled) {
		t.Fatal("waiting cancellation lost")
	}
	release()
	release()
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.active != 0 || len(g.sources) != 0 || len(g.users) != 0 || len(g.queue) != 0 {
		t.Fatal("admission capacity leaked")
	}
}

func TestAdmissionQueueBoundTimeoutAndUserLimit(t *testing.T) {
	c := Defaults()
	c.Queue = 1
	c.QueuePerUser = 1
	c.PerUser = 1
	c.WaitMillis = 30
	g := New(c)
	_, done, err := g.Acquire(t.Context(), source("one", 3306), "user", Read)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	finished := make(chan error, 1)
	go func() {
		_, release, err := g.Acquire(t.Context(), source("one", 3306), "user", Read)
		if release != nil {
			release()
		}
		finished <- err
	}()
	queued(t, g, 1)
	if _, release, err := g.Acquire(t.Context(), source("two", 3307), "new", Read); !errors.Is(err, ErrBusy) || release != nil {
		t.Fatal("queue overflow admitted")
	}
	if !errors.Is(<-finished, ErrBusy) {
		t.Fatal("wait did not expire")
	}
	done()
	_, release, err := g.Acquire(t.Context(), source("one", 3306), "user", Read)
	if err != nil {
		t.Fatal("timeout leaked capacity", err)
	}
	release()
}

func TestChangeRemainsSerializedAcrossSourceAddressRotation(t *testing.T) {
	g := New(Defaults())
	_, release, err := g.Acquire(t.Context(), source("rotating", 3306), "first", Change)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, done, err := g.Acquire(ctx, source("rotating", 3307), "second", Change); !errors.Is(err, context.DeadlineExceeded) || done != nil {
		t.Fatal("address rotation allowed overlapping changes", err)
	}
	release()
	_, done, err := g.Acquire(t.Context(), source("rotating", 3307), "second", Change)
	if err != nil {
		t.Fatal("rotated source did not regain capacity", err)
	}
	done()
}

func TestAdmissionLimitsAndCancellationRaces(t *testing.T) {
	c := Defaults()
	c.Reads = 2
	c.PerSource = 2
	c.PerUser = 1
	c.WaitMillis = 1000
	g := New(c)
	var workers sync.WaitGroup
	for i := range 100 {
		workers.Go(func() {
			ctx, cancel := context.WithCancel(t.Context())
			if i%2 == 0 {
				cancel()
			}
			defer cancel()
			_, release, err := g.Acquire(ctx, source("one", 3306), fmt.Sprint(i%4), Read)
			if err != nil {
				return
			}
			defer release()
			g.mu.Lock()
			defer g.mu.Unlock()
			if g.active > 2 || g.sources["one"] > 2 {
				t.Error("N+1 exceeded active budget")
			}
		})
	}
	workers.Wait()
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.active != 0 || len(g.queue) != 0 {
		t.Fatal("race leaked capacity")
	}
}

func TestConnectionBudgetAcrossAliasesAndFailedDial(t *testing.T) {
	c := Defaults()
	c.Connections = 3
	c.GroupConnections = 2
	c.Groups = map[string]string{"a:1": "physical", "b:2": "physical"}
	b := NewConnections(c)
	var peers []net.Conn
	dial := func(context.Context, string, string) (net.Conn, error) {
		a, z := net.Pipe()
		peers = append(peers, z)
		return a, nil
	}
	defer func() {
		for _, p := range peers {
			p.Close()
		}
	}()
	a, err := b.Dial(t.Context(), "tcp", "a:1", dial)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	z, err := b.Dial(t.Context(), "tcp", "b:2", dial)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	if _, err = b.Dial(t.Context(), "tcp", "a:1", dial); !errors.Is(err, ErrBusy) {
		t.Fatal("N+1 bypassed group cap")
	}
	a.Close()
	a.Close()
	failure := errors.New("dial failed")
	_, err = b.Dial(t.Context(), "tcp", "a:1", func(context.Context, string, string) (net.Conn, error) { return nil, failure })
	if !errors.Is(err, failure) {
		t.Fatal(err)
	}
	replacement, err := b.Dial(t.Context(), "tcp", "a:1", dial)
	if err != nil {
		t.Fatal("failed dial leaked slot", err)
	}
	replacement.Close()
	z.Close()
	if b.active != 0 || len(b.groups) != 0 {
		t.Fatal("closed sockets leaked capacity")
	}
}

func TestResourceConfigurationFailsClosed(t *testing.T) {
	for _, input := range []string{
		"{\"per_user\":0}", "{\"per_group\":1}", "{\"reads\":100}", "{\"group_connections\":100}",
		"{\"wait_millis\":30001}", "{\"unknown\":1}", "{} {}",
		"{\"groups\":{\"db:5432\":\"\"}}", "{\"groups\":{\"db\":\"group\"}}",
		"{\"groups\":{\"DB:5432\":\"one\",\"db.:5432\":\"two\"}}",
	} {
		path := filepath.Join(t.TempDir(), "limits.json")
		if err := os.WriteFile(path, []byte(input), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil {
			t.Fatal("invalid resource configuration accepted", input)
		}
	}
}
