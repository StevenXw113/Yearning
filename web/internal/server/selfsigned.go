package server

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"time"
)

// InitCertificate creates a persistent pair once. Never replace a deployed
// certificate on restart, including when the requested lifetime changes.
func InitCertificate(c Config) error {
	if err := c.validate(); err != nil {
		return err
	}
	if c.HTTPS.SelfSignedYears == 0 {
		return errors.New("set HTTPS.SelfSignedYears to 1..10 to generate an IP certificate")
	}
	for _, path := range []string{c.HTTPS.CertFile, c.HTTPS.KeyFile} {
		if _, err := os.Lstat(path); err == nil {
			return (&certificates{}).reload(c)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	// The Web root is publicly served. Resolve directory links before writing a key.
	root, err := realDir(c.Server.StaticDir)
	if err != nil {
		return err
	}
	keyDir, err := realDir(filepath.Dir(c.HTTPS.KeyFile))
	if err != nil {
		return err
	}
	if rel, err := filepath.Rel(root, keyDir); err == nil && filepath.IsLocal(rel) {
		return errors.New("HTTPS.KeyFile must be outside StaticDir")
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	u, _ := url.Parse(c.Server.PublicURL)
	now := time.Now().UTC().Truncate(time.Second)
	leaf := &x509.Certificate{
		Subject:     pkix.Name{CommonName: "Yearning Web"},
		IPAddresses: []net.IP{net.ParseIP(u.Hostname())},
		NotBefore:   now, NotAfter: now.AddDate(c.HTTPS.SelfSignedYears, 0, 0),
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	certDER, err := x509.CreateCertificate(rand.Reader, leaf, leaf, &key.PublicKey, key)
	if err != nil {
		return err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return err
	}
	if err := writeNewPEM(c.HTTPS.KeyFile, "PRIVATE KEY", keyDER, 0600); err != nil {
		return fmt.Errorf("create HTTPS key: %w", err)
	}
	if err := writeNewPEM(c.HTTPS.CertFile, "CERTIFICATE", certDER, 0644); err != nil {
		return errors.Join(fmt.Errorf("create HTTPS certificate: %w", err), os.Remove(c.HTTPS.KeyFile))
	}
	return nil
}

func realDir(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

func writeNewPEM(path, kind string, der []byte, mode os.FileMode) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	if err := errors.Join(pem.Encode(f, &pem.Block{Type: kind, Bytes: der}), f.Close()); err != nil {
		return errors.Join(err, os.Remove(path))
	}
	return nil
}
