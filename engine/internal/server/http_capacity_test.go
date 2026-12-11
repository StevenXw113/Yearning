package server

import (
	"engine/governance"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type heldResponse struct {
	header  http.Header
	started chan<- struct{}
	finish  <-chan struct{}
}

func (w *heldResponse) Header() http.Header { return w.header }
func (w *heldResponse) WriteHeader(int)     {}
func (w *heldResponse) Write(p []byte) (int, error) {
	w.started <- struct{}{}
	<-w.finish
	return len(p), nil
}

func TestHTTPBoundIncludesSlowResponseLifetime(t *testing.T) {
	h := NewHandler(NewEngine(), "test")
	limit := governance.HandlerLimit()
	started := make(chan struct{}, limit)
	finish := make(chan struct{})
	var workers sync.WaitGroup
	defer func() { close(finish); workers.Wait() }()
	for range limit {
		workers.Go(func() {
			r := httptest.NewRequest(http.MethodGet, "/v1/engines", nil)
			r.Header.Set("Authorization", "Bearer test")
			h.ServeHTTP(&heldResponse{header: http.Header{}, started: started, finish: finish}, r)
		})
	}
	for range limit {
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatal("response did not start")
		}
	}
	r := httptest.NewRequest(http.MethodGet, "/v1/engines", nil)
	r.Header.Set("Authorization", "Bearer test")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("slow responses allowed unbounded handlers: %d", w.Code)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if w.Code != http.StatusOK {
		t.Fatal("overload blocked health probe")
	}
	r = httptest.NewRequest(http.MethodPost, "/v1/osc", strings.NewReader(`{"version":1,"operation":"cancel","job_id":"missing"}`))
	r.Header.Set("Authorization", "Bearer test")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatal("slow responses blocked bounded cancellation control lane")
	}
}
