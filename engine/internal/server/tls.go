package server

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"os"
)

// LoadServerTLS 未配置 TLS 时返回 nil；启用时 cert+key 必配，clientCA 非空时同时要求
// 并校验客户端证书（mTLS，双向身份）。TLS12 下限：TLS1.0/1.1 已不安全。
func LoadServerTLS(certFile, keyFile, clientCA string) (*tls.Config, error) {
	if certFile == "" && keyFile == "" && clientCA == "" {
		return nil, nil
	}
	if certFile == "" || keyFile == "" {
		return nil, errors.New("TLS requires both server certificate and key")
	}
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, errors.New("invalid TLS server certificate/key configuration")
	}
	cfg := &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	if clientCA != "" {
		pem, err := os.ReadFile(clientCA)
		if err != nil {
			return nil, errors.New("cannot load TLS client CA certificate")
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, errors.New("invalid TLS client CA certificate")
		}
		cfg.ClientAuth = tls.RequireAndVerifyClientCert
		cfg.ClientCAs = pool
	}
	return cfg, nil
}
