package server

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"sync/atomic"
	"time"
)

// A failed rotation must never replace the last usable key pair.
type certificates struct {
	current atomic.Pointer[tls.Certificate]
}

func (s *certificates) reload(c Config) error {
	pair, err := tls.LoadX509KeyPair(c.HTTPS.CertFile, c.HTTPS.KeyFile)
	if err != nil {
		return err
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return err
	}
	u, _ := url.Parse(c.Server.PublicURL)
	if err := leaf.VerifyHostname(u.Hostname()); err != nil {
		return err
	}
	now := time.Now()
	if now.Before(leaf.NotBefore) || !now.Before(leaf.NotAfter) {
		return errors.New("web certificate outside validity period")
	}
	pair.Leaf = leaf
	s.current.Store(&pair)
	return nil
}

func (s *certificates) watch(ctx context.Context, c Config) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	var nextWarning time.Time
	for {
		leaf := s.current.Load().Leaf
		if time.Until(leaf.NotAfter) < 30*24*time.Hour && time.Now().After(nextWarning) {
			slog.Warn("web certificate expires soon", "expires", leaf.NotAfter)
			nextWarning = time.Now().Add(24 * time.Hour)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if err := s.reload(c); err != nil {
				slog.Error("keeping previous web certificate", "reason", err)
			}
		}
	}
}

func preflight(c Config, cert *certificates) error {
	if err := c.validate(); err != nil {
		return err
	}
	if err := cert.reload(c); err != nil {
		return fmt.Errorf("load web TLS: %w", err)
	}
	root, err := os.OpenRoot(c.Server.StaticDir)
	if err != nil {
		return err
	}
	defer root.Close()
	if info, err := root.Stat("index.html"); err != nil || !info.Mode().IsRegular() {
		return errors.New("missing frontend index.html")
	}
	return nil
}

func Validate(c Config) error { return preflight(c, &certificates{}) }

func Run(ctx context.Context, c Config) error {
	if c.HTTPS.SelfSignedYears != 0 {
		if err := InitCertificate(c); err != nil {
			return err
		}
	}
	var cert certificates
	if err := preflight(c, &cert); err != nil {
		return err
	}
	root, err := os.OpenRoot(c.Server.StaticDir)
	if err != nil {
		return err
	}
	defer root.Close()
	srv := &http.Server{
		Addr:              c.Server.Listen,
		Handler:           handler(c, root),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       90 * time.Second,
		TLSConfig:         &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return cert.current.Load(), nil }},
	}
	ln, err := net.Listen("tcp", srv.Addr)
	if err != nil {
		return err
	}
	watchCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go cert.watch(watchCtx, c)
	done := make(chan error, 1)
	go func() { done <- srv.ServeTLS(ln, "", "") }()
	slog.Info("Yearning Web ready", "listen", srv.Addr)
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
	}
	shutdown, stop := context.WithTimeout(context.Background(), 15*time.Second)
	defer stop()
	if err := srv.Shutdown(shutdown); err != nil {
		_ = srv.Close()
		return err
	}
	if err := <-done; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// Probe the local listener with normal certificate and name checks, even if the
// public browser address is a host port mapped to a different container port.
func Check(c Config) error {
	public, _ := url.Parse(c.Server.PublicURL)
	host, port, _ := net.SplitHostPort(c.Server.Listen)
	if host == "" || net.ParseIP(host).IsUnspecified() {
		host = "127.0.0.1"
	}
	data, err := os.ReadFile(c.HTTPS.CertFile)
	if err != nil {
		return err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(data) {
		return errors.New("cannot read web certificate")
	}
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, ServerName: public.Hostname(), MinVersion: tls.VersionTLS12}}
	defer transport.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+net.JoinHostPort(host, port)+"/front/", nil)
	if err != nil {
		return err
	}
	req.Host = httpsHost(public.Host)
	res, err := transport.RoundTrip(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("web probe: %s", res.Status)
	}
	return nil
}
