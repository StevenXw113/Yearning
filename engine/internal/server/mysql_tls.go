package server

import (
	"crypto/tls"
	"crypto/x509"
	"errors"

	"engine/api"
)

func mysqlTLSConfig(src *api.DataSource) (*tls.Config, error) {
	if src.Ca == "" && src.Cert == "" && src.Key == "" {
		return nil, nil
	}
	cfg := &tls.Config{ServerName: src.Ip, MinVersion: tls.VersionTLS12}
	if src.Ca != "" {
		roots := x509.NewCertPool()
		if !roots.AppendCertsFromPEM([]byte(src.Ca)) {
			return nil, errors.New("invalid MySQL CA certificate")
		}
		cfg.RootCAs = roots
	}
	if src.Cert != "" || src.Key != "" {
		pair, err := tls.X509KeyPair([]byte(src.Cert), []byte(src.Key))
		if err != nil {
			return nil, errors.New("invalid MySQL client certificate/key pair")
		}
		cfg.Certificates = []tls.Certificate{pair}
	}
	return cfg, nil
}
