package server

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"engine/api"
)

func TestServerTLSConfigurationFailsClosed(t *testing.T) {
	if cfg, err := LoadServerTLS("", "", ""); cfg != nil || err != nil {
		t.Fatal("unconfigured TLS must preserve explicit plaintext operation")
	}
	const secret = "private-file-path-sentinel"
	for _, files := range [][3]string{
		{secret, "", ""},
		{"", secret, ""},
		{"", "", secret},
		{secret, "", secret},
		{"", secret, secret},
		{secret, secret, ""},
	} {
		for range 3 {
			cfg, err := LoadServerTLS(files[0], files[1], files[2])
			if cfg != nil || err == nil || strings.Contains(err.Error(), secret) {
				t.Fatal("partial or invalid TLS silently disabled encryption or exposed configuration")
			}
		}
	}
	cert, key, _, _, _ := genTLSArtifacts(t, t.TempDir())
	invalidCA := filepath.Join(t.TempDir(), "invalid-ca")
	if err := os.WriteFile(invalidCA, []byte(secret), 0600); err != nil {
		t.Fatal(err)
	}
	for _, ca := range []string{secret, invalidCA} {
		cfg, err := LoadServerTLS(cert, key, ca)
		if cfg != nil || err == nil || strings.Contains(err.Error(), secret) {
			t.Fatal("invalid client CA was accepted or exposed")
		}
	}
}

// 生成自签 CA / 服务端证书 / 客户端证书（测试专用，内存生成落临时目录）。
func genTLSArtifacts(t *testing.T, dir string) (serverCert, serverKey, clientCert, clientKey, caPath string) {
	t.Helper()
	caKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	caTpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "test-ca"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
	}
	caDER, _ := x509.CreateCertificate(rand.Reader, caTpl, caTpl, &caKey.PublicKey, caKey)

	issue := func(cn string, isServer bool) (string, string) {
		key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		tpl := &x509.Certificate{
			SerialNumber: big.NewInt(time.Now().UnixNano()),
			Subject:      pkix.Name{CommonName: cn},
			IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
			NotBefore:    time.Now().Add(-time.Hour),
			NotAfter:     time.Now().Add(time.Hour),
			KeyUsage:     x509.KeyUsageDigitalSignature,
			ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth, x509.ExtKeyUsageServerAuth},
		}
		if isServer {
			tpl.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
			tpl.DNSNames = []string{"127.0.0.1"}
		} else {
			tpl.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}
		}
		der, _ := x509.CreateCertificate(rand.Reader, tpl, mustCert(t, caDER), &key.PublicKey, caKey)
		certPath := filepath.Join(dir, cn+".crt")
		keyPath := filepath.Join(dir, cn+".key")
		writePEM(t, certPath, "CERTIFICATE", der)
		writePEM(t, keyPath, "PRIVATE KEY", mustMarshalPK8(t, key))
		return certPath, keyPath
	}

	caPath = filepath.Join(dir, "ca.crt")
	writePEM(t, caPath, "CERTIFICATE", caDER)
	serverCert, serverKey = issue("server", true)
	clientCert, clientKey = issue("client", false)
	return
}

func mustCert(t *testing.T, der []byte) *x509.Certificate {
	t.Helper()
	c, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func mustMarshalPK8(t *testing.T, k *ecdsa.PrivateKey) []byte {
	t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

func writePEM(t *testing.T, path, blockType string, der []byte) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	_ = pem.Encode(f, &pem.Block{Type: blockType, Bytes: der})
}

// TestMTLSEndToEnd mTLS 端到端：引擎要求并校验客户端证书——
// 带证书的客户端可用，不带/错 CA 的客户端被拒。
func TestMTLSEndToEnd(t *testing.T) {
	dir := t.TempDir()
	serverCert, serverKey, clientCert, clientKey, caPath := genTLSArtifacts(t, dir)

	tlsCfg, err := LoadServerTLS(serverCert, serverKey, caPath)
	if err != nil {
		t.Fatalf("LoadServerTLS: %v", err)
	}
	srv := httptest.NewUnstartedServer(NewHandler(NewEngine(), ""))
	srv.TLS = tlsCfg
	srv.StartTLS()
	defer srv.Close()

	clientPool := x509.NewCertPool()
	clientPool.AppendCertsFromPEM(mustRead(t, caPath))
	body, _ := json.Marshal(&api.CheckRequest{Source: &api.DataSource{Kind: "mysql"},
		Sql: "SELECT 1"})

	// 带客户端证书：可用
	cert, err := tls.LoadX509KeyPair(clientCert, clientKey)
	if err != nil {
		t.Fatal(err)
	}
	good := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{
		RootCAs:      clientPool,
		Certificates: []tls.Certificate{cert},
	}}, Timeout: 10 * time.Second}
	rep, err := good.Post(srv.URL+"/v1/check", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("持有效客户端证书应可用: %v", err)
	}
	rep.Body.Close()
	if rep.StatusCode != http.StatusOK {
		t.Fatalf("持有效客户端证书应可用: status=%d", rep.StatusCode)
	}

	// 不带客户端证书：握手被拒
	anon := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{
		RootCAs: clientPool,
	}}, Timeout: 10 * time.Second}
	if _, err := anon.Post(srv.URL+"/v1/check", "application/json", bytes.NewReader(body)); err == nil {
		t.Fatal("无客户端证书应被 mTLS 拒绝")
	}
}

// TestPlainStillWorks 引擎未配 TLS 时明文客户端照常可用（内网现状兼容）。
func TestPlainStillWorks(t *testing.T) {
	srv := httptest.NewServer(NewHandler(NewEngine(), ""))
	defer srv.Close()
	body, _ := json.Marshal(&api.CheckRequest{Source: &api.DataSource{Kind: "mysql"},
		Sql: "SELECT 1"})
	rep, err := http.Post(srv.URL+"/v1/check", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("明文模式不应受影响: %v", err)
	}
	rep.Body.Close()
	if rep.StatusCode != http.StatusOK {
		t.Fatalf("明文模式不应受影响: status=%d", rep.StatusCode)
	}
}

func mustRead(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
