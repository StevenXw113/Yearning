package server

import (
	"crypto/tls"
	"crypto/x509"
	"engine/sqlpool"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"engine/api"
)

func TestMySQLTLSVerifiesServerAndClientCertificates(t *testing.T) {
	serverCert, serverKey, clientCert, clientKey, ca := genTLSArtifacts(t, t.TempDir())
	src := &api.DataSource{Ip: "127.0.0.1", Port: 3306, Ca: string(mustRead(t, ca)), Cert: string(mustRead(t, clientCert)), Key: string(mustRead(t, clientKey))}
	cfg, err := mysqlConfig(src, "db")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.TLS == nil || cfg.TLS.InsecureSkipVerify || cfg.AllowFallbackToPlaintext || cfg.TLS.MinVersion < tls.VersionTLS12 || len(cfg.TLS.Certificates) != 1 {
		t.Fatal("MySQL TLS configuration permits downgrade or skips certificate validation")
	}
	dsn := cfg.FormatDSN()
	if !strings.Contains(dsn, "tls=true") || strings.Contains(dsn, "preferred") || strings.Contains(dsn, "skip-verify") {
		t.Fatal("MySQL DSN permits plaintext fallback")
	}
	pair, err := tls.LoadX509KeyPair(serverCert, serverKey)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(mustRead(t, ca))
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{pair}, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: roots, MinVersion: tls.VersionTLS12}
	srv.StartTLS()
	defer srv.Close()
	_, _, _, _, otherCA := genTLSArtifacts(t, t.TempDir())
	wrongRoots := x509.NewCertPool()
	wrongRoots.AppendCertsFromPEM(mustRead(t, otherCA))
	for _, tc := range []struct {
		name string
		edit func(*tls.Config)
		ok   bool
	}{
		{"valid mutual TLS", func(*tls.Config) {}, true},
		{"wrong server name", func(c *tls.Config) { c.ServerName = "wrong.example" }, false},
		{"untrusted server CA", func(c *tls.Config) { c.RootCAs = wrongRoots }, false},
		{"missing client certificate", func(c *tls.Config) { c.Certificates = nil }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := cfg.TLS.Clone()
			tc.edit(c)
			transport := &http.Transport{TLSClientConfig: c}
			defer transport.CloseIdleConnections()
			client := &http.Client{Transport: transport, Timeout: 3 * time.Second}
			response, err := client.Get(srv.URL)
			if response != nil {
				response.Body.Close()
			}
			if (err == nil) != tc.ok {
				t.Fatalf("TLS request success = %v, want %v", err == nil, tc.ok)
			}
		})
	}
}

func TestMySQLTLSRejectsPartialAndMalformedCertificates(t *testing.T) {
	_, _, clientCert, clientKey, ca := genTLSArtifacts(t, t.TempDir())
	_, _, _, differentKey, _ := genTLSArtifacts(t, t.TempDir())
	const secret = "private-key-sentinel"
	for _, src := range []*api.DataSource{
		{Ca: secret},
		{Cert: string(mustRead(t, clientCert))},
		{Key: string(mustRead(t, clientKey))},
		{Ca: string(mustRead(t, ca)), Cert: secret, Key: secret},
		{Cert: string(mustRead(t, clientCert)), Key: string(mustRead(t, differentKey))},
	} {
		src.Ip, src.Port = "127.0.0.1", 3306
		for range 3 {
			if _, err := mysqlPool(src, "invalid_tls"); err == nil || strings.Contains(err.Error(), secret) {
				t.Fatal("invalid TLS accepted or key material leaked")
			}
		}
	}
}

func TestMySQLTLSPoolConcurrentReuse(t *testing.T) {
	_, _, clientCert, clientKey, ca := genTLSArtifacts(t, t.TempDir())
	src := &api.DataSource{Ip: "127.0.0.1", Port: 3306, Ca: string(mustRead(t, ca)), Cert: string(mustRead(t, clientCert)), Key: string(mustRead(t, clientKey))}
	var pools [32]*sqlpool.Lease
	var workers sync.WaitGroup
	for i := range pools {
		workers.Go(func() {
			var err error
			pools[i], err = mysqlPool(src, "concurrent_tls_pool")
			if err != nil {
				t.Error("valid TLS configuration failed")
			}
		})
	}
	workers.Wait()
	if pools[0] == nil {
		t.Fatal("TLS pool was not created")
	}
	t.Cleanup(func() {
		for _, pool := range pools {
			if pool != nil {
				pool.Close()
			}
		}
	})
	for _, pool := range pools {
		if pool.DB != pools[0].DB {
			t.Fatal("concurrent TLS connections created distinct cached pools")
		}
	}
}
