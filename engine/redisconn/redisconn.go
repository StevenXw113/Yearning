// Package redisconn owns explicit Redis topology, TLS and retry options.
package redisconn

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"engine/governance"
	"errors"
	"fmt"
	"github.com/redis/go-redis/v9"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const Timeout = 15 * time.Second

type Config struct {
	Address            string
	Port               int
	Mode               string // standalone, proxy, cluster; required
	DB                 int
	Username, Password string
	CA, Cert, Key      string // PEM content
}

func BuildOptions(cfg Config) (*redis.UniversalOptions, error) {
	mode := strings.ToLower(strings.TrimSpace(cfg.Mode))
	if mode != "standalone" && mode != "proxy" && mode != "cluster" {
		return nil, errors.New("Redis mode must be standalone, proxy or cluster")
	}
	if cfg.DB < 0 || (mode == "cluster" && cfg.DB != 0) {
		return nil, errors.New("invalid Redis database: Cluster only supports db0")
	}
	address := strings.TrimSpace(cfg.Address)
	if address == "" {
		return nil, errors.New("Redis address is required")
	}
	tlsEnabled := cfg.CA != "" || cfg.Cert != "" || cfg.Key != ""
	if strings.Contains(address, "://") {
		u, err := url.Parse(address)
		if err != nil || (u.Scheme != "redis" && u.Scheme != "rediss") || u.Host == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
			return nil, errors.New("invalid Redis URI; configure credentials and database in separate fields")
		}
		tlsEnabled = tlsEnabled || u.Scheme == "rediss"
		address = u.Host
	}
	port := cfg.Port
	if port == 0 {
		port = 6379
	}
	if port < 1 || port > 65535 {
		return nil, errors.New("invalid Redis port")
	}
	addrs := strings.Split(address, ",")
	if mode != "cluster" && len(addrs) != 1 {
		return nil, errors.New("standalone and proxy modes require one endpoint")
	}
	for i, addr := range addrs {
		addr = strings.TrimSpace(addr)
		if addr == "" || strings.ContainsAny(addr, " \t\r\n/@?#") {
			return nil, errors.New("invalid Redis endpoint")
		}
		bare := strings.Trim(addr, "[]")
		if net.ParseIP(bare) != nil || !strings.Contains(addr, ":") {
			addr = net.JoinHostPort(bare, strconv.Itoa(port))
		}
		host, p, err := net.SplitHostPort(addr)
		n, perr := strconv.Atoi(p)
		if err != nil || perr != nil || host == "" || n < 1 || n > 65535 {
			return nil, errors.New("invalid Redis endpoint or port")
		}
		addrs[i] = addr
	}
	var tc *tls.Config
	if (cfg.Cert == "") != (cfg.Key == "") {
		return nil, errors.New("Redis certificate and key must be paired")
	}
	if tlsEnabled {
		tc = &tls.Config{MinVersion: tls.VersionTLS12}
		if cfg.CA != "" {
			roots := x509.NewCertPool()
			if !roots.AppendCertsFromPEM([]byte(cfg.CA)) {
				return nil, errors.New("invalid Redis CA PEM")
			}
			tc.RootCAs = roots
		}
		if cfg.Cert != "" {
			cert, err := tls.X509KeyPair([]byte(cfg.Cert), []byte(cfg.Key))
			if err != nil {
				return nil, errors.New("invalid Redis certificate or key PEM")
			}
			tc.Certificates = []tls.Certificate{cert}
		}
	}
	return &redis.UniversalOptions{Dialer: func(ctx context.Context, network, address string) (net.Conn, error) {
		return governance.Sockets.DialTLS(ctx, network, address, tc)
	}, Addrs: addrs, DB: cfg.DB, Username: cfg.Username, Password: cfg.Password, TLSConfig: tc,
		DialTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second, PoolTimeout: 5 * time.Second,
		PoolSize: 4, MaxIdleConns: 1, MaxRetries: -1, MaxRedirects: -1, ContextTimeoutEnabled: true, ConnMaxIdleTime: 5 * time.Minute}, nil
}

func Open(ctx context.Context, cfg Config) (redis.UniversalClient, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	opts, err := BuildOptions(cfg)
	if err != nil {
		return nil, err
	}
	var client redis.UniversalClient
	if strings.EqualFold(strings.TrimSpace(cfg.Mode), "cluster") {
		client = redis.NewClusterClient(opts.Cluster())
	} else {
		client = redis.NewClient(opts.Simple())
	}
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	if err := client.Ping(ctx).Err(); err != nil {
		_ = client.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("Redis connection or authentication failed")
	}
	return client, nil
}
