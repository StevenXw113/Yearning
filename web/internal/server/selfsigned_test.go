package server

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func webConfig(t *testing.T, listen string, years int) string {
	t.Helper()
	t.Setenv("WEB_PUBLIC_URL", "")
	t.Setenv("WEB_SELF_SIGNED_YEARS", "")
	dir := t.TempDir()
	root := filepath.Join(dir, "dist")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "index.html"), []byte("index"), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "web.toml")
	conf := fmt.Sprintf(`[Server]
Listen = %q
StaticDir = %q
[HTTPS]
CertFile = %q
KeyFile = %q
SelfSignedYears = %d
[Backend]
URL = "http://127.0.0.1:8000"
`, listen, root, filepath.Join(dir, "tls.crt"), filepath.Join(dir, "tls.key"), years)
	if err := os.WriteFile(path, []byte(conf), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSelfSignedIP(t *testing.T) {
	for _, tc := range []struct {
		listen, origin, ip string
		years              int
	}{
		{"192.0.2.10:9443", "https://192.0.2.10:9443", "192.0.2.10", 10},
		{"[2001:db8::1]:443", "https://[2001:db8::1]", "2001:db8::1", 1},
	} {
		t.Run(tc.listen, func(t *testing.T) {
			c, err := Load(webConfig(t, tc.listen, tc.years))
			if err != nil || c.Server.PublicURL != tc.origin {
				t.Fatalf("got %q: %v", c.Server.PublicURL, err)
			}
			if Validate(c) == nil {
				t.Fatal("validation should not create missing certificates")
			}
			if err := InitCertificate(c); err != nil {
				t.Fatal(err)
			}
			if err := Validate(c); err != nil {
				t.Fatal(err)
			}
			pair, err := tls.LoadX509KeyPair(c.HTTPS.CertFile, c.HTTPS.KeyFile)
			if err != nil {
				t.Fatal(err)
			}
			leaf, err := x509.ParseCertificate(pair.Certificate[0])
			if err != nil {
				t.Fatal(err)
			}
			if leaf.IsCA || !leaf.NotAfter.Equal(leaf.NotBefore.AddDate(tc.years, 0, 0)) || leaf.VerifyHostname("192.0.2.11") == nil {
				t.Fatal("unexpected scope or lifetime")
			}
			roots := x509.NewCertPool()
			roots.AddCert(leaf)
			if _, err := leaf.Verify(x509.VerifyOptions{Roots: roots, DNSName: tc.ip}); err != nil {
				t.Fatal(err)
			}
			if info, err := os.Stat(c.HTTPS.KeyFile); err != nil || runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
				t.Fatal("private key missing or accessible to other users")
			}
			c.HTTPS.SelfSignedYears = 2
			if err := InitCertificate(c); err != nil {
				t.Fatal(err)
			}
			again, err := tls.LoadX509KeyPair(c.HTTPS.CertFile, c.HTTPS.KeyFile)
			if err != nil || !bytes.Equal(again.Certificate[0], leaf.Raw) {
				t.Fatal("restart replaced an existing identity")
			}
		})
	}
}

func TestSelfSignedConfiguration(t *testing.T) {
	for _, listen := range []string{":8443", "0.0.0.0:8443", "[::]:443", "127.0.0.1:0", "127.0.0.1:65536"} {
		if _, err := Load(webConfig(t, listen, 1)); err == nil {
			t.Errorf("derived an origin for invalid or wildcard listener %q", listen)
		}
	}
	path := webConfig(t, ":8443", 0)
	t.Setenv("WEB_PUBLIC_URL", "https://192.0.2.1:30443")
	c, err := Load(path)
	if err != nil || InitCertificate(c) == nil {
		t.Fatal("external mode must not generate a key")
	}
	for _, years := range []string{"-1", "11", "1.5", "bad"} {
		t.Setenv("WEB_SELF_SIGNED_YEARS", years)
		if _, err := Load(path); err == nil {
			t.Errorf("accepted lifetime %q", years)
		}
	}
	t.Setenv("WEB_SELF_SIGNED_YEARS", "5")
	c, err = Load(path)
	if err != nil || c.Server.PublicURL != "https://192.0.2.1:30443" || c.HTTPS.SelfSignedYears != 5 {
		t.Fatalf("invalid mapped port configuration: %v", err)
	}
	if err := InitCertificate(c); err != nil {
		t.Fatal(err)
	}
	c.Server.PublicURL = "https://192.0.2.1:9443"
	if err := Validate(c); err != nil {
		t.Fatal(err)
	}
	c.Server.PublicURL = "https://192.0.2.2:9443"
	if InitCertificate(c) == nil {
		t.Fatal("wrong IP must fail, not overwrite")
	}
}

func TestSelfSignedKeySafety(t *testing.T) {
	c, err := Load(webConfig(t, "127.0.0.1:9443", 1))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{c.HTTPS.CertFile, c.HTTPS.KeyFile} {
		if err := os.WriteFile(path, []byte("existing"), 0600); err != nil {
			t.Fatal(err)
		}
		if InitCertificate(c) == nil {
			t.Fatal("accepted partial pair")
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != "existing" {
			t.Fatal("existing file changed")
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	c.HTTPS.KeyFile = filepath.Join(c.Server.StaticDir, "tls.key")
	if InitCertificate(c) == nil {
		t.Fatal("created a key under the public static directory")
	}
}
