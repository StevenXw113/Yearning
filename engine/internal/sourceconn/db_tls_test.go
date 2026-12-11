package sourceconn

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"strings"
	"sync"
	"testing"
	"time"
)

func testMySQLCACert(t *testing.T) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test CA"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func TestInitDSNRejectsPartialTLSWithoutPlaintextFallback(t *testing.T) {
	for _, input := range []DSN{
		{CA: "SECRET-invalid-CA"},
		{Cert: "SECRET-certificate"},
		{Key: "SECRET-private-key"},
		{CA: testMySQLCACert(t), Cert: "SECRET-certificate"},
		{Cert: "SECRET-certificate", Key: "SECRET-private-key"},
	} {
		if connector, err := MySQLConnector(input); err == nil || connector != nil || strings.Contains(err.Error(), "SECRET") {
			t.Errorf("TLS configuration did not fail safely: connector nonempty=%v err=%v", connector != nil, err)
		}
	}
}

func TestInitDSNServerTLSAndConcurrentHostIsolation(t *testing.T) {
	ca := testMySQLCACert(t)
	var wg sync.WaitGroup
	for _, host := range []string{"mysql-one.example", "mysql-two.example"} {
		for i := 0; i < 16; i++ {
			wg.Go(func() {
				cfg, err := newMySQLConfig(DSN{Host: host, Port: 3306, CA: ca})
				if err != nil {
					t.Error(err)
					return
				}
				if cfg.TLS == nil || cfg.TLS.InsecureSkipVerify || cfg.TLS.MinVersion < tls.VersionTLS12 || cfg.TLS.ServerName != host {
					t.Errorf("TLS policy not applied for host %s", host)
				}
			})
		}
	}
	wg.Wait()
}

func TestInitDSNCannotCreateUnboundedGlobalTLSRegistrations(t *testing.T) {
	ca := testMySQLCACert(t)
	if dsn, err := InitDSN(DSN{Host: "rotation.example", Port: 3306, CA: ca}); err == nil || dsn != "" {
		t.Fatal("custom TLS material must use a connector, not a global DSN registry")
	}
}
