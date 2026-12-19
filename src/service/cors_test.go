package service

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/cookieY/yee"
)

func TestCORSOrigins(t *testing.T) {
	const list = ", https://ui.example.test/, , http://localhost:5173,"
	for _, tc := range []struct{ config, origin, want string }{
		{"", "https://ui.example.test", "*"},
		{"*", "https://ui.example.test", "*"},
		{list, "https://ui.example.test", "https://ui.example.test"},
		{list, "http://localhost:5173", "http://localhost:5173"},
		{list, "https://other.example.test", ""},
	} {
		cors, err := corsMiddleware(tc.config)
		if err != nil {
			t.Fatal(err)
		}
		app := yee.New()
		app.Use(cors)
		app.GET("/", func(c yee.Context) error { return c.String(http.StatusOK, "ok") })
		for _, method := range []string{http.MethodGet, http.MethodOptions} {
			req := httptest.NewRequest(method, "/", nil)
			req.Header.Set("Origin", tc.origin)
			if method == http.MethodOptions {
				req.Header.Set("Access-Control-Request-Method", http.MethodGet)
			}
			w := httptest.NewRecorder()
			app.ServeHTTP(w, req)
			if got := w.Header().Get("Access-Control-Allow-Origin"); got != tc.want {
				t.Errorf("%s %q with %q: got %q, want %q", method, tc.origin, tc.config, got, tc.want)
			}
		}
	}
}

func TestCORSRejectsInvalidConfiguration(t *testing.T) {
	for _, raw := range []string{" ", ", ,", "https://ui.example.test,*", "ui.example.test", "https://ui.example.test/app", "https://ui.example.test?x=1", "https://user@ui.example.test"} {
		if _, err := corsMiddleware(raw); err == nil {
			t.Errorf("expected configuration error for %q", raw)
		}
	}
}
