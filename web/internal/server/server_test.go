package server

import (
	"bufio"
	"bytes"
	"context"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/websocket"
)

func setup(t *testing.T, backend http.Handler) (Config, *httptest.Server) {
	t.Helper()
	api := httptest.NewServer(backend)
	t.Cleanup(api.Close)
	front := httptest.NewUnstartedServer(nil)
	t.Cleanup(front.Close)
	t.Setenv("WEB_PUBLIC_URL", "https://"+front.Listener.Addr().String())
	cfg, err := Load("../../web.toml.template")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Server.StaticDir = t.TempDir()
	cfg.Backend.URL = api.URL
	cfg.Security.MaxBodyMiB = 1
	if err := os.Mkdir(filepath.Join(cfg.Server.StaticDir, "assets"), 0700); err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{"index.html": "index", "assets/index-aBCd1234.js": strings.Repeat("asset", 500), "icon.png": "icon"} {
		if err := os.WriteFile(filepath.Join(cfg.Server.StaticDir, k), []byte(v), 0600); err != nil {
			t.Fatal(err)
		}
	}
	root, err := os.OpenRoot(cfg.Server.StaticDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	front.Config.Handler = handler(cfg, root)
	front.StartTLS()
	front.Client().Timeout = 4 * time.Second
	return cfg, front
}

func TestWeb(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(old)
	_, s := setup(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Forwarded-Proto") != "https" || r.Header.Get("X-Forwarded-Host") != r.Host || r.Header.Get("X-Forwarded-For") != "127.0.0.1" || r.Header.Get("Forwarded") != "" {
			t.Error("incorrect upstream headers")
		}
		if r.URL.Path == "/sso/callback" {
			if r.URL.Query().Get("code") != "secret-code" {
				t.Error("lost callback")
			}
			http.SetCookie(w, &http.Cookie{Name: "session", Value: "fake-cookie", Secure: true, HttpOnly: true})
		}
		fmt.Fprint(w, "api")
	}))
	for _, tc := range []struct {
		path string
		code int
		body string
	}{
		{"/", 200, "index"}, {"/front/", 200, "index"}, {"/front/assets/index-aBCd1234.js", 200, strings.Repeat("asset", 500)}, {"/icon.png", 200, "icon"},
		{"/front/assets/", 404, ""}, {"/readyz", 404, ""}, {"/metrics", 404, ""}, {"/something", 404, ""},
		{"/sso/callback?code=secret-code", 200, "api"}, {"/api/access", 200, "api"}, {"/lang", 200, "api"}, {"/fetch", 200, "api"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			req, _ := http.NewRequest("GET", s.URL+tc.path, nil)
			for _, k := range []string{"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto"} {
				req.Header.Set(k, "untrusted")
			}
			res, err := s.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			data, err := io.ReadAll(res.Body)
			if err != nil || res.StatusCode != tc.code || tc.body != "" && string(data) != tc.body {
				t.Errorf("status %d length %d err %v", res.StatusCode, len(data), err)
			}
			if tc.body == "index" && res.Header.Get("Cache-Control") != "no-cache" {
				t.Error("cached entry")
			}
			if strings.HasSuffix(tc.path, ".js") && (!strings.Contains(res.Header.Get("Cache-Control"), "immutable") || !res.Uncompressed) {
				t.Error("versioned asset cache or compression missing")
			}
			if strings.HasPrefix(tc.path, "/sso/") && (len(res.Cookies()) != 1 || !res.Cookies()[0].Secure) {
				t.Error("cookie not preserved")
			}
		})
	}
	for _, v := range []string{"secret-code", "fake-cookie"} {
		if strings.Contains(logs.String(), v) {
			t.Error("log contains private data")
		}
	}
	for _, code := range []int{413, 421} {
		req, _ := http.NewRequest("POST", s.URL+"/api/common/post", strings.NewReader(strings.Repeat(".", 1<<20+1)))
		if code == 421 {
			req.Host = "other.invalid"
		}
		res, err := s.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != code {
			t.Errorf("got %d want %d", res.StatusCode, code)
		}
	}
}

func TestEventStream(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	_, s := setup(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept-Encoding") != "" {
			t.Error("unexpected stream compression")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: start\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	res, err := s.Client().Post(s.URL+"/api/ai-assistant/sessions/1/messages", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	line, err := bufio.NewReader(res.Body).ReadString('\n')
	if err != nil || line != "data: start\n" {
		t.Fatalf("missing first event: %v", err)
	}
}

func TestWebSocket(t *testing.T) {
	ws := websocket.Server{Handshake: func(cfg *websocket.Config, r *http.Request) error {
		if r.Header.Get("Sec-WebSocket-Protocol") != "test-protocol" {
			t.Error("lost subprotocol")
		}
		return nil
	}, Handler: func(conn *websocket.Conn) {
		defer conn.Close()
		var msg string
		if websocket.Message.Receive(conn, &msg) == nil {
			websocket.Message.Send(conn, msg)
		}
	}}
	_, s := setup(t, ws)
	cfg, err := websocket.NewConfig("wss"+strings.TrimPrefix(s.URL, "https")+"/api/query/results", s.URL)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Protocol = []string{"test-protocol"}
	cfg.TlsConfig = s.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	conn, err := cfg.DialContext(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(3 * time.Second))
	if err := websocket.Message.Send(conn, "hello"); err != nil {
		t.Fatal(err)
	}
	var msg string
	if err := websocket.Message.Receive(conn, &msg); err != nil || msg != "hello" {
		t.Fatalf("echo failed: %v", err)
	}
}

func TestCertificateAndProbe(t *testing.T) {
	c, s := setup(t, http.NotFoundHandler())
	u, _ := url.Parse(s.URL)
	c.Server.Listen = u.Host
	dir := t.TempDir()
	c.HTTPS.CertFile = filepath.Join(dir, "cert")
	c.HTTPS.KeyFile = filepath.Join(dir, "key")
	pair := s.TLS.Certificates[0]
	key, err := x509.MarshalPKCS8PrivateKey(pair.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	for file, block := range map[string]*pem.Block{c.HTTPS.CertFile: {Type: "CERTIFICATE", Bytes: pair.Certificate[0]}, c.HTTPS.KeyFile: {Type: "PRIVATE KEY", Bytes: key}} {
		if err := os.WriteFile(file, pem.EncodeToMemory(block), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var cert certificates
	if err := cert.reload(c); err != nil {
		t.Fatal(err)
	}
	before := cert.current.Load()
	if err := Check(c); err != nil {
		t.Fatal(err)
	}
	c.Server.PublicURL = "https://192.0.2.5"
	if cert.reload(c) == nil || before != cert.current.Load() {
		t.Error("accepted wrong IP SAN or dropped last good cert")
	}
	c.Server.PublicURL = s.URL
	c.HTTPS.KeyFile += ".missing"
	if cert.reload(c) == nil || before != cert.current.Load() {
		t.Error("accepted incomplete rotation")
	}
	for _, raw := range []string{"http://example.org", "https://host/path", "https://user@host", "https://host:0", "https://example.com/", "https://2001:db8::2:443"} {
		c.Server.PublicURL = raw
		if c.validate() == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}

func TestHTTPSAuthority(t *testing.T) {
	cfg, _ := setup(t, http.NotFoundHandler())
	cfg.Server.PublicURL = "https://192.0.2.5:443"
	cfg.Backend.URL = "https://192.0.2.5"
	if cfg.validate() == nil {
		t.Fatal("accepted equivalent frontend and backend origins")
	}
	cfg.Backend.URL = "http://127.0.0.1:8000"
	root, err := os.OpenRoot(cfg.Server.StaticDir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	for _, host := range []string{"192.0.2.5", "[2001:db8::1]", "intranet.example"} {
		for _, configured := range []string{"", ":443", ":8443"} {
			cfg.Server.PublicURL = "https://" + host + configured
			h := handler(cfg, root)
			for _, authority := range []string{host, host + ":443", host + ":8443", host + ":8443:443", host + ":", "different.example"} {
				req := httptest.NewRequest("GET", "/front/", nil)
				req.Host = authority
				w := httptest.NewRecorder()
				h.ServeHTTP(w, req)
				want := http.StatusMisdirectedRequest
				if authority == host+configured || configured != ":8443" && (authority == host || authority == host+":443") {
					want = http.StatusOK
				}
				if w.Code != want {
					t.Errorf("configured %s, Host %s: got %d want %d", cfg.Server.PublicURL, authority, w.Code, want)
				}
			}
		}
	}
}
