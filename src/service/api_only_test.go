package service

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAPIOnlyRoutes(t *testing.T) {
	cors, err := corsMiddleware("")
	if err != nil {
		t.Fatal(err)
	}
	h := businessHandler(cors)
	for _, tc := range []struct {
		path string
		code int
	}{{"/", 404}, {"/front/", 404}, {"/front/index.html", 404}, {"/sso/state", 200}, {"/lang", 200}} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if rec.Code != tc.code {
			t.Errorf("%s: got %d, want %d", tc.path, rec.Code, tc.code)
		}
	}
}

func TestAPIBind(t *testing.T) {
	t.Setenv("YEARNING_BIND_IP", "invalid")
	if ln, err := listenAPI("0"); err == nil {
		ln.Close()
		t.Fatal("invalid bind address accepted")
	}
	t.Setenv("YEARNING_BIND_IP", "127.0.0.1")
	ln, err := listenAPI("0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if ln.Addr().String()[:10] != "127.0.0.1:" {
		t.Error("not bound to loopback")
	}
}
