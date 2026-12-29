package server

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"
)

var versioned = regexp.MustCompile(`^assets/[^/]+-[A-Za-z0-9_-]{8,}\.[A-Za-z0-9]+$`)

// The deployment root must contain only the published Vue build, never configuration or keys.
func static(root *os.Root, cfg Config) echo.HandlerFunc {
	return func(c *echo.Context) error {
		r, w := c.Request(), c.Response()
		name := strings.TrimPrefix(r.URL.Path, "/front/")
		switch r.URL.Path {
		case "/", "/front/":
			name = "index.html"
		case "/icon.png":
			name = "icon.png"
		}
		if !fs.ValidPath(name) || strings.ContainsAny(name, `\:`) || strings.Contains("/"+name, "/.") {
			return echo.ErrNotFound
		}
		f, err := root.Open(name)
		if err != nil {
			return echo.ErrNotFound
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() {
			return echo.ErrNotFound
		}
		cache := "no-cache"
		if cfg.Static.EnableCache && versioned.MatchString(name) {
			cache = fmt.Sprintf("public, max-age=%d, immutable", cfg.Static.AssetMaxAge)
		}
		w.Header().Set("Cache-Control", cache)
		http.ServeContent(w, r, name, info.ModTime(), f)
		return nil
	}
}

func proxy(cfg Config) echo.HandlerFunc {
	target, _ := url.Parse(cfg.Backend.URL)
	tr := &http.Transport{
		DialContext:         (&net.Dialer{Timeout: time.Duration(cfg.Backend.ConnectTimeout) * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		MaxIdleConnsPerHost: 32, IdleConnTimeout: time.Duration(cfg.Backend.IdleTimeout) * time.Second,
		ResponseHeaderTimeout: time.Duration(cfg.Backend.ResponseHeaderTimeout) * time.Second,
		TLSHandshakeTimeout:   10 * time.Second, DisableCompression: true,
	}
	forward := middleware.ProxyWithConfig(middleware.ProxyConfig{
		Balancer:  middleware.NewRoundRobinBalancer([]*middleware.ProxyTarget{{Name: "api", URL: target}}),
		Transport: tr, RetryCount: 0,
		ErrorHandler: func(c *echo.Context, err error) error {
			var tooBig *http.MaxBytesError
			if errors.As(err, &tooBig) {
				return c.NoContent(http.StatusRequestEntityTooLarge)
			}
			return c.NoContent(http.StatusBadGateway)
		},
	})(func(*echo.Context) error { return echo.ErrNotFound })
	return func(c *echo.Context) error {
		r := c.Request()
		if r.Method == http.MethodConnect || r.Method == http.MethodTrace {
			return echo.ErrMethodNotAllowed
		}
		limit := int64(cfg.Security.MaxBodyMiB) << 20
		if r.ContentLength > limit {
			return c.NoContent(http.StatusRequestEntityTooLarge)
		}
		if r.Body != http.NoBody {
			r.Body = http.MaxBytesReader(c.Response(), r.Body, limit)
		}
		// The web service is the TLS edge. Do not trust proxy metadata from the browser.
		for key := range r.Header {
			if strings.HasPrefix(strings.ToLower(key), "x-forwarded-") {
				r.Header.Del(key)
			}
		}
		r.Header.Del("Forwarded")
		r.Header.Del("X-Real-IP")
		r.Header.Set("X-Forwarded-Host", r.Host)
		// Do not opt change requests into transport-level replay on a stale connection.
		r.Header.Del("Idempotency-Key")
		r.Header.Del("X-Idempotency-Key")
		if strings.HasPrefix(r.URL.Path, "/api/ai-assistant/") || strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
			r.Header.Del("Accept-Encoding")
		}
		return forward(c)
	}
}

func handler(cfg Config, root *os.Root) *echo.Echo {
	e := echo.New()
	public, _ := url.Parse(cfg.Server.PublicURL)
	publicHost := httpsHost(public.Host)
	e.Use(func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			r := c.Request()
			if !strings.EqualFold(httpsHost(r.Host), publicHost) {
				return c.NoContent(http.StatusMisdirectedRequest)
			}
			c.Response().Header().Set("X-Content-Type-Options", "nosniff")
			c.Response().Header().Set("Referrer-Policy", "no-referrer")
			c.Response().Header().Set("X-Frame-Options", "SAMEORIGIN")
			if !cfg.Log.AccessLog {
				return next(c)
			}
			start := time.Now()
			err := next(c)
			status := http.StatusOK
			if res, unwrapErr := echo.UnwrapResponse(c.Response()); unwrapErr == nil {
				status = res.Status
			}
			if err != nil {
				status = http.StatusInternalServerError
				var he *echo.HTTPError
				if errors.As(err, &he) {
					status = he.Code
				}
			}
			// Only route patterns, no paths, query strings, headers, bodies or upstream errors.
			slog.Info("request", "method", r.Method, "route", c.Path(), "status", status, "elapsed", time.Since(start))
			return err
		}
	})
	files := static(root, cfg)
	if cfg.Static.EnableGzip {
		files = middleware.GzipWithConfig(middleware.GzipConfig{MinLength: 1024, Skipper: func(c *echo.Context) bool { return c.Request().Header.Get("Range") != "" }})(files)
	}
	for _, p := range []string{"/", "/front/*", "/icon.png"} {
		e.GET(p, files)
		e.HEAD(p, files)
	}
	e.GET("/front", func(c *echo.Context) error { return c.Redirect(308, "/front/") })
	api := proxy(cfg)
	for _, p := range []string{"/api/*", "/sso/*", "/fetch", "/lang"} {
		e.Any(p, api)
	}
	return e
}
