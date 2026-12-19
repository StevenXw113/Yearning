package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Admission and WaitGroup.Add share the same mutex so draining cannot miss
// a racing request, including a WebSocket hijacked from net/http.
type primaryGate struct {
	mu      sync.Mutex
	handler http.Handler
	active  sync.WaitGroup
}
type connKey struct{}

func (g *primaryGate) set(h http.Handler) {
	g.mu.Lock()
	g.handler = h
	g.mu.Unlock()
}
func (g *primaryGate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/livez" {
		w.WriteHeader(http.StatusOK)
		return
	}
	g.mu.Lock()
	h := g.handler
	if h != nil {
		g.active.Add(1)
	}
	g.mu.Unlock()
	if h == nil {
		http.Error(w, "not primary", http.StatusServiceUnavailable)
		return
	}
	defer g.active.Done()
	if r.URL.Path == "/readyz" {
		w.WriteHeader(http.StatusOK)
		return
	}
	if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		if conn, ok := r.Context().Value(connKey{}).(net.Conn); ok {
			stop := context.AfterFunc(r.Context(), func() { _ = conn.Close() })
			defer stop()
		}
	}
	h.ServeHTTP(w, r)
}

type primaryTerm struct {
	gate                    *primaryGate
	initialize              func(context.Context) (http.Handler, error)
	tasks                   []func(context.Context)
	interval, grace, settle time.Duration
}

// A term never re-enters election. On lost ownership or drain timeout the
// caller must terminate the process, not release the lock while work may run.
func (p primaryTerm) run(parent context.Context, lock primaryLock) error {
	ctx, cancel := context.WithCancel(context.WithoutCancel(parent))
	defer cancel()
	verify := func() error {
		// Independent of the signal context: retain ownership throughout drain.
		check, stop := context.WithTimeout(context.Background(), lockTimeout)
		defer stop()
		if err := lock.verify(check); err != nil {
			return fmt.Errorf("primary lock verification failed: %w", err)
		}
		return nil
	}
	release := func(err error) error {
		releaseCtx, stop := context.WithTimeout(context.Background(), lockTimeout)
		defer stop()
		return errors.Join(err, lock.release(releaseCtx))
	}
	// Do not run schema changes until the previous owner's detection window
	// has elapsed and we have rechecked ownership on the same session.
	if p.settle > 0 {
		select {
		case <-parent.Done():
			return release(nil)
		case <-time.After(p.settle):
		}
	}
	if parent.Err() != nil {
		return release(nil)
	}
	if err := verify(); err != nil {
		return err
	}
	if parent.Err() != nil {
		return release(nil)
	}
	ready := make(chan http.Handler, 1)
	finished := make(chan error, 1)
	var workers sync.WaitGroup
	go func() {
		h, err := p.initialize(ctx)
		if err == nil {
			ready <- h
			// Only the supervisor starts workers, and never after calling cancel.
			<-ctx.Done()
			p.gate.active.Wait()
			workers.Wait()
		}
		finished <- err
	}()
	ticker := time.NewTicker(p.interval)
	defer ticker.Stop()
	stopping := parent.Done()
	var deadline <-chan time.Time
	for {
		select {
		case h := <-ready:
			if err := verify(); err != nil {
				return err
			}
			if parent.Err() == nil {
				for _, task := range p.tasks {
					workers.Go(func() { task(ctx) })
				}
				p.gate.set(h)
				slog.Info("primary ready")
			}
		case <-ticker.C:
			if err := verify(); err != nil {
				p.gate.set(nil)
				return err
			}
		case <-stopping:
			p.gate.set(nil)
			cancel()
			stopping = nil
			deadline = time.After(p.grace)
		case err := <-finished:
			if errors.Is(err, context.Canceled) && parent.Err() != nil {
				err = nil
			}
			return release(err)
		case <-deadline:
			return errors.New("primary drain timed out")
		}
	}
}
