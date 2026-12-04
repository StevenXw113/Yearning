package observability

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"Yearning-go/src/lib/metrics"

	"github.com/cookieY/yee"
	"github.com/cookieY/yee/middleware"
	"golang.org/x/net/websocket"
)

func TestHTTPLogOmitsUntrustedRequestFields(t *testing.T) {
	var output bytes.Buffer
	e := yee.New()
	install(e, slog.New(slog.NewJSONHandler(&output, nil)))
	e.GET("/api/v2/source/:id", func(c yee.Context) error {
		return c.ServerError(http.StatusForbidden, "permission denied")
	})
	before := metrics.HTTPRequestsTotal.With("/api/v2/source/:id", "GET", "error").Value()
	authBefore := metrics.HTTPAuthDeniedTotal.Value()
	for i := 0; i < 3; i++ {
		req := httptest.NewRequest(http.MethodGet, "/api/v2/source/SECRET-path?password=SECRET-query&sql=SELECT+secret", nil)
		req.Header.Set("Authorization", "Bearer SECRET-token")
		req.Header.Set("Cookie", "session=SECRET-cookie")
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status=%d", rec.Code)
		}
	}
	got := output.String()
	for _, private := range []string{"SECRET", "password", "SELECT", "Cookie", "Authorization"} {
		if strings.Contains(got, private) {
			t.Errorf("request data leaked: %s", private)
		}
	}
	for _, field := range []string{"http_request_completed", "/api/v2/source/:id", "status", "403", "duration_ms"} {
		if !strings.Contains(got, field) {
			t.Errorf("missing diagnostic %q", field)
		}
	}
	if got := metrics.HTTPRequestsTotal.With("/api/v2/source/:id", "GET", "error").Value() - before; got != 3 {
		t.Fatalf("failure count=%d", got)
	}
	if got := metrics.HTTPAuthDeniedTotal.Value() - authBefore; got != 3 {
		t.Fatalf("authorization failures=%d", got)
	}
}

func TestHTTPInternalErrorsAreRedactedBeforeGzip(t *testing.T) {
	for _, compressed := range []bool{false, true} {
		e := yee.New()
		e.Use(middleware.Gzip())
		install(e, slog.New(slog.NewJSONHandler(io.Discard, nil)))
		e.GET("/failure", func(c yee.Context) error { return errors.New("SELECT SECRET password=TOKEN") })
		e.GET("/multiple", func(c yee.Context) error {
			c.Response().WriteHeader(http.StatusInternalServerError)
			_, _ = c.Response().WriteString("SECRET")
			_, _ = c.Response().Write([]byte("TOKEN"))
			return nil
		})
		e.GET("/flush", func(c yee.Context) error {
			c.Response().Header().Set("Content-Length", "9999")
			c.Response().WriteHeader(http.StatusInternalServerError)
			c.Response().Flush()
			_, err := c.Response().WriteString("SECRET")
			return err
		})
		e.GET("/ok", func(c yee.Context) error { return c.JSON(http.StatusOK, map[string]string{"value": "normal"}) })
		for _, path := range []string{"/failure", "/multiple", "/flush", "/ok"} {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			if compressed {
				req.Header.Set("Accept-Encoding", "gzip")
			}
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, req)
			body := rec.Body.Bytes()
			if compressed {
				reader, err := gzip.NewReader(bytes.NewReader(body))
				if err != nil {
					t.Fatalf("%s invalid gzip: %v", path, err)
				}
				body, err = io.ReadAll(reader)
				reader.Close()
				if err != nil {
					t.Fatal(err)
				}
			}
			if path == "/ok" {
				if rec.Code != http.StatusOK || string(body) != "{\"value\":\"normal\"}\n" {
					t.Fatalf("normal JSON changed: status=%d body=%q", rec.Code, body)
				}
			} else if rec.Code != http.StatusInternalServerError || string(body) != "Internal Server Error" {
				t.Fatalf("unsafe error: status=%d body=%q", rec.Code, body)
			}
			if path != "/ok" && rec.Result().Header.Get("Content-Length") != "" {
				t.Fatal("unsafe error retained original content length")
			}
		}
	}
}

func TestHTTPSafeWriterPreservesWebsocketUpgrade(t *testing.T) {
	e := yee.New()
	e.Use(middleware.Gzip())
	install(e, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	e.GET("/ws", func(c yee.Context) error {
		websocket.Handler(func(ws *websocket.Conn) {
			defer ws.Close()
			_ = websocket.Message.Send(ws, "normal")
		}).ServeHTTP(c.Response(), c.Request())
		return nil
	})
	srv := httptest.NewServer(e)
	defer srv.Close()
	ws, err := websocket.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/ws", "", srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	var message string
	if err := websocket.Message.Receive(ws, &message); err != nil || message != "normal" {
		t.Fatalf("websocket broken: message=%q err=%v", message, err)
	}
}

func TestHTTPPanicIsRedactedAndObserved(t *testing.T) {
	var output bytes.Buffer
	e := yee.New()
	e.Use(middleware.Gzip())
	install(e, slog.New(slog.NewJSONHandler(&output, nil)))
	e.GET("/panic", func(c yee.Context) error { panic("SECRET panic message") })
	before := metrics.HTTPRequestsTotal.With("/panic", "GET", "error").Value()
	req := httptest.NewRequest(http.MethodGet, "/panic?token=SECRET", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("panic status=%d", rec.Code)
	}
	reader, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(reader)
	reader.Close()
	if err != nil || string(body) != "Internal Server Error" || strings.Contains(output.String(), "SECRET") {
		t.Fatalf("panic was not safely handled: err=%v", err)
	}
	if got := metrics.HTTPRequestsTotal.With("/panic", "GET", "error").Value() - before; got != 1 {
		t.Fatalf("panic missing from metrics: %d", got)
	}
	if !strings.Contains(output.String(), "panic") {
		t.Fatal("panic missing from safe log")
	}
}

func TestHTTPMetricsConcurrentAndUnknownRoutes(t *testing.T) {
	var output bytes.Buffer
	e := yee.New()
	install(e, slog.New(slog.NewJSONHandler(&output, nil)))
	e.GET("/ok", func(c yee.Context) error { return c.String(http.StatusOK, "ok") })
	before := metrics.HTTPRequestsTotal.With("/ok", "GET", "ok").Value()
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Go(func() {
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ok?token=SECRET", nil))
			if rec.Code != http.StatusOK {
				t.Errorf("status=%d", rec.Code)
			}
		})
	}
	wg.Wait()
	if got := metrics.HTTPRequestsTotal.With("/ok", "GET", "ok").Value() - before; got != 32 {
		t.Fatalf("concurrent count=%d", got)
	}
	for _, method := range []string{"SECRET-method", http.MethodGet} {
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(method, "/SECRET-path?token=SECRET-query", nil))
	}
	if strings.Contains(output.String(), "SECRET") {
		t.Fatal("unknown route or method leaked into diagnostics")
	}
}
