package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestEnginePathsRequireAuthAndHaveNoVersionAliases(t *testing.T) {
	h := NewHandler(nil, "fixture")
	for _, path := range []string{"/check", "/exec", "/source", "/read", "/query", "/osc", "/merge-alter-tables", "/engines"} {
		// An empty POST reaches the decoder but never executes a datasource operation.
		method, status := http.MethodPost, http.StatusBadRequest
		if path == "/engines" {
			method, status = http.MethodGet, http.StatusOK
		}
		check := func(url string, authenticated bool, want int) {
			t.Helper()
			req := httptest.NewRequest(method, url, nil)
			if authenticated {
				req.Header.Set("Authorization", "Bearer fixture")
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != want {
				t.Errorf("%s %s: got %d, want %d", method, url, rec.Code, want)
			}
		}
		check(path, false, http.StatusUnauthorized)
		check(path, true, status)
		for _, version := range []string{"v1", "v2", "v3", "v4", "v10"} {
			check("/"+version+path, true, http.StatusNotFound)
		}
	}
}
