package observability

import (
	"io"
	"log/slog"
	"net/http"
	"time"

	"Yearning-go/src/lib/metrics"

	"github.com/cookieY/yee"
)

// Install replaces framework logs that may include URL queries or raw errors.
// Explicit application loggers retain their own outputs.
func Install(e *yee.Core) { install(e, slog.Default()) }

func install(e *yee.Core, log *slog.Logger) {
	e.SetLogOut(io.Discard)
	e.Use(func(c yee.Context) error {
		start := time.Now()
		websocket := c.IsWebsocket()
		original := c.Response()
		c.SetResponse(&safeResponseWriter{ResponseWriter: original})
		defer c.SetResponse(original)
		defer func() {
			panicked := recover() != nil
			if panicked {
				c.Response().WriteHeader(http.StatusInternalServerError)
				_, _ = c.Response().WriteString("Internal Server Error")
				c.Crash()
			}
			route := c.Path()
			if route == "" {
				route = "unknown"
			}
			method := safeMethod(c.Request().Method)
			status := c.Response().Status()
			result := "ok"
			if status >= http.StatusBadRequest {
				result = "error"
			}
			elapsed := time.Since(start)
			metrics.HTTPRequestsTotal.With(route, method, result).Inc()
			if status == http.StatusUnauthorized || status == http.StatusForbidden {
				metrics.HTTPAuthDeniedTotal.Inc()
			}
			if !websocket {
				metrics.HTTPRequestDuration.Observe(elapsed)
			}
			attrs := []any{"route", route, "method", method, "status", status, "duration_ms", elapsed.Milliseconds(), "websocket", websocket, "panic", panicked}
			if result == "error" {
				log.Warn("http_request_completed", attrs...)
			} else {
				log.Info("http_request_completed", attrs...)
			}
		}()
		c.Next()
		return nil
	})
}

type safeResponseWriter struct {
	yee.ResponseWriter
	redacted bool
}

func (w *safeResponseWriter) Write(body []byte) (int, error) {
	if w.Status() < http.StatusInternalServerError {
		return w.ResponseWriter.Write(body)
	}
	if w.redacted {
		return len(body), nil
	}
	w.redacted = true
	w.redactHeaders()
	_, err := w.ResponseWriter.Write([]byte("Internal Server Error"))
	if err != nil {
		return 0, err
	}
	return len(body), nil
}

func (w *safeResponseWriter) WriteString(body string) (int, error) {
	return w.Write([]byte(body))
}

func (w *safeResponseWriter) WriteHeaderNow() {
	if w.Status() >= http.StatusInternalServerError {
		w.redactHeaders()
	}
	w.ResponseWriter.WriteHeaderNow()
}

func (w *safeResponseWriter) Flush() {
	w.WriteHeaderNow()
	w.ResponseWriter.Flush()
}

func (w *safeResponseWriter) redactHeaders() {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Del("Content-Length")
}

func safeMethod(method string) string {
	switch method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodHead, http.MethodOptions:
		return method
	default:
		return "other"
	}
}
