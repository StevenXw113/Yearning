package localadmin

import (
	"Yearning-go/src/model"
	"strings"

	"net/http/httptest"
	"testing"
	"time"
)

func TestLocalSessionBoundaries(t *testing.T) {
	old := model.C.LocalAdmin
	defer func() { model.C.LocalAdmin = old }()
	model.C.LocalAdmin.Enable = true
	for _, tt := range []struct {
		peer, host, origin, proxy string
		ok                        bool
	}{
		{"127.0.0.1:9000", "127.0.0.1:8000", "http://127.0.0.1:8000", "", true},
		{"192.0.2.5:9000", "127.0.0.1:8000", "http://127.0.0.1:8000", "", false},
		{"127.0.0.1:9000", "127.0.0.1:8000", "http://other.test", "", false},
		{"127.0.0.1:9000", "127.0.0.1:8000", "", "", false},
		{"127.0.0.1:9000", "other.test:8000", "http://other.test:8000", "", false},
		{"127.0.0.1:9000", "127.0.0.1:8000", "http://127.0.0.1:8000", "192.0.2.5", false},
	} {
		r := httptest.NewRequest("POST", "/", nil)
		r.RemoteAddr = tt.peer
		r.Host = tt.host
		r.Header.Set("Origin", tt.origin)
		if tt.proxy != "" {
			r.Header.Set("X-Forwarded-For", tt.proxy)
		}
		if Allowed(r) != tt.ok {
			t.Fatalf("origin check: %+v", tt)
		}
	}
	first := Start()
	second := Start()
	defer End(second)
	End(first)
	if Valid(first) || !Valid(second) || !Active() {
		t.Fatal("expected exactly one live session")
	}
	current.Lock()
	current.expires = time.Now().Add(-time.Second)
	current.Unlock()
	if Active() {
		t.Fatal("expired session accepted")
	}
	model.C.LocalAdmin.Enable = false
	if Active() {
		t.Fatal("disabled login accepted")
	}
}
func TestOriginAndPassword(t *testing.T) {
	old := model.C.LocalAdmin
	defer func() { model.C.LocalAdmin = old }()
	model.C.LocalAdmin.Enable = true
	model.C.LocalAdmin.Origin = "https://platform.example"
	for _, raw := range []string{"http://platform.example", "https://example/path", "https://user@example", "https://example?x=1"} {
		if ValidOrigin(raw) {
			t.Fatal(raw)
		}
	}
	req := httptest.NewRequest("POST", "https://platform.example/", nil)
	req.Header.Set("Origin", model.C.LocalAdmin.Origin)
	if !ValidOrigin(model.C.LocalAdmin.Origin) || !Allowed(req) {
		t.Fatal("valid configured site rejected")
	}
	model.C.LocalAdmin.Origin += ":443"
	if !Allowed(req) {
		t.Fatal("browser omitted default port")
	}
	req.Header.Set("Origin", "https://other.example")
	if Allowed(req) {
		t.Fatal("cross-site submission accepted")
	}
	if ValidPassword("short") || ValidPassword(strings.Repeat("密", 25)) || !ValidPassword(strings.Repeat("密", 15)) {
		t.Fatal("password length")
	}
}
