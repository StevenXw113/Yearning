package service

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

type testLock struct {
	lost     atomic.Bool
	released atomic.Bool
}

func (l *testLock) verify(context.Context) error {
	if l.lost.Load() {
		return errors.New("lost")
	}
	return nil
}
func (l *testLock) release(ctx context.Context) error {
	if l.released.Swap(true) {
		return errors.New("duplicate release")
	}
	return ctx.Err()
}
func probe(g http.Handler, path string) int {
	w := httptest.NewRecorder()
	g.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	return w.Code
}
func awaitReady(t *testing.T, gate *primaryGate) {
	t.Helper()
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
		if probe(gate, "/readyz") == 200 {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("primary not ready")
}
func awaitTerm(t *testing.T, end <-chan error) error {
	t.Helper()
	select {
	case err := <-end:
		return err
	case <-time.After(3 * time.Second):
		t.Fatal("term did not exit")
		return nil
	}
}
func TestElectionOnlyWaitsForContention(t *testing.T) {
	failed := errors.New("metadata unavailable")
	for _, tc := range []struct {
		name        string
		standby     bool
		first, want error
		attempts    int
	}{
		{"default", false, errPrimaryBusy, errPrimaryBusy, 1},
		{"standby", true, errPrimaryBusy, nil, 2},
		{"query failure", true, failed, failed, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			attempts := 0
			got, err := elect(t.Context(), tc.standby, time.Millisecond, func(context.Context) (primaryLock, error) {
				attempts++
				if attempts == 1 {
					return nil, tc.first
				}
				return &testLock{}, nil
			})
			if !errors.Is(err, tc.want) || attempts != tc.attempts || (got == nil) != (err != nil) {
				t.Fatalf("attempts=%d lock=%v err=%v", attempts, got, err)
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	_, err := elect(ctx, true, time.Hour, func(context.Context) (primaryLock, error) { cancel(); return nil, errPrimaryBusy })
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestPrimaryGatesInitializationAndDrainsBeforeRelease(t *testing.T) {
	gate, lock := &primaryGate{}, &testLock{}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	initStarted, recovered := make(chan struct{}), make(chan struct{})
	started, draining, finishWorker := make(chan struct{}), make(chan struct{}), make(chan struct{})
	entered, finishHTTP := make(chan struct{}), make(chan struct{})
	term := primaryTerm{gate: gate, interval: time.Millisecond * 5, grace: 2 * time.Second,
		initialize: func(ctx context.Context) (http.Handler, error) {
			close(initStarted)
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-recovered:
			}
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { close(entered); <-finishHTTP; w.WriteHeader(204) }), nil
		}, tasks: []func(context.Context){func(ctx context.Context) { close(started); <-ctx.Done(); close(draining); <-finishWorker }}}
	end := make(chan error, 1)
	go func() { end <- term.run(ctx, lock) }()
	<-initStarted
	if probe(gate, "/livez") != 200 || probe(gate, "/readyz") != 503 || probe(gate, "/api") != 503 {
		t.Fatal("incorrect standby gate")
	}
	select {
	case <-started:
		t.Fatal("worker started before recovery")
	default:
	}
	close(recovered)
	awaitReady(t, gate)
	<-started
	response := make(chan int, 1)
	go func() { response <- probe(gate, "/api") }()
	<-entered
	stop()
	<-draining
	if probe(gate, "/readyz") != 503 || probe(gate, "/api") != 503 || lock.released.Load() {
		t.Fatal("drain admitted work or released early")
	}
	close(finishHTTP)
	if <-response != 204 || lock.released.Load() {
		t.Fatal("worker still active")
	}
	close(finishWorker)
	if err := awaitTerm(t, end); err != nil || !lock.released.Load() {
		t.Fatalf("shutdown: %v", err)
	}
}

func TestPrimaryFailStop(t *testing.T) {
	for _, scenario := range []string{"lost before migration", "initialization failed", "lost while serving", "drain deadline"} {
		t.Run(scenario, func(t *testing.T) {
			gate, lock := &primaryGate{}, &testLock{}
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			var initialized atomic.Bool
			unblock := make(chan struct{})
			defer close(unblock)
			term := primaryTerm{gate: gate, interval: 5 * time.Millisecond, grace: 30 * time.Millisecond,
				initialize: func(ctx context.Context) (http.Handler, error) {
					initialized.Store(true)
					if scenario == "initialization failed" {
						return nil, errors.New("recovery failed")
					}
					return http.NotFoundHandler(), nil
				}, tasks: []func(context.Context){func(ctx context.Context) { <-ctx.Done(); <-unblock }}}
			lock.lost.Store(scenario == "lost before migration")
			end := make(chan error, 1)
			go func() { end <- term.run(ctx, lock) }()
			switch scenario {
			case "lost while serving":
				awaitReady(t, gate)
				lock.lost.Store(true)
			case "drain deadline":
				awaitReady(t, gate)
				stop()
			}
			if err := awaitTerm(t, end); err == nil {
				t.Fatal("failure reported as success")
			}
			if initialized.Load() != (scenario != "lost before migration") || probe(gate, "/readyz") != 503 || lock.released.Load() != (scenario == "initialization failed") {
				t.Fatal("unsafe initialization, readiness or release")
			}
		})
	}
}

func TestPrimaryHandoffWaitsForOldWorker(t *testing.T) {
	first, second := &testLock{}, &testLock{}
	oldCtx, stopOld := context.WithCancel(t.Context())
	defer stopOld()
	nextCtx, stopNext := context.WithCancel(t.Context())
	defer stopNext()
	handler := func(context.Context) (http.Handler, error) { return http.NotFoundHandler(), nil }
	old := primaryTerm{gate: &primaryGate{}, initialize: handler, interval: time.Millisecond * 5, grace: 2 * time.Second}
	next := primaryTerm{gate: &primaryGate{}, initialize: handler, interval: time.Millisecond * 5, grace: 2 * time.Second}
	draining, complete := make(chan struct{}), make(chan struct{})
	old.tasks = []func(context.Context){func(ctx context.Context) { <-ctx.Done(); close(draining); <-complete }}
	oldDone, nextDone := make(chan error, 1), make(chan error, 1)
	go func() { oldDone <- old.run(oldCtx, first) }()
	awaitReady(t, old.gate)
	contended := make(chan struct{}, 1)
	go func() {
		l, err := elect(nextCtx, true, time.Millisecond, func(context.Context) (primaryLock, error) {
			if !first.released.Load() {
				select {
				case contended <- struct{}{}:
				default:
				}
				return nil, errPrimaryBusy
			}
			return second, nil
		})
		if err == nil {
			err = next.run(nextCtx, l)
		}
		nextDone <- err
	}()
	<-contended
	stopOld()
	<-draining
	if probe(old.gate, "/readyz") != 503 || probe(next.gate, "/readyz") != 503 || first.released.Load() {
		t.Fatal("handoff while old worker still active")
	}
	close(complete)
	if err := awaitTerm(t, oldDone); err != nil {
		t.Fatal(err)
	}
	awaitReady(t, next.gate)
	if probe(old.gate, "/readyz") != 503 {
		t.Fatal("retired primary readmitted requests")
	}
	stopNext()
	if err := awaitTerm(t, nextDone); err != nil || !second.released.Load() {
		t.Fatalf("new primary shutdown: %v", err)
	}
}
