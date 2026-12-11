// Package postgresconn shares PostgreSQL connection semantics across the app and engine.
package postgresconn

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/json"
	"engine/api"
	"engine/governance"
	"engine/sqlpool"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

const Timeout = 10 * time.Second

type Config struct {
	Address, Database, SSLMode string
	Port                       int
	Username, Password, Schema string
	CA, Cert, Key              string
}

func Parse(c Config) (*pgx.ConnConfig, error) {
	namespace := &api.ConnectionConfig{Kind: "postgres", Postgres: &api.PostgresConnectionConfig{Address: c.Address, Port: c.Port, Database: c.Database, SSLMode: c.SSLMode}}
	if err := namespace.Validate("postgres"); err != nil {
		return nil, err
	}
	if c.Username == "" || strings.ContainsRune(c.Schema, 0) {
		return nil, errors.New("invalid PostgreSQL username or schema")
	}
	u := url.URL{Scheme: "postgres", Host: net.JoinHostPort(c.Address, strconv.Itoa(c.Port)), Path: "/" + c.Database, User: url.UserPassword(c.Username, c.Password)}
	q := url.Values{"sslmode": {"disable"}, "connect_timeout": {"10"}, "application_name": {"yearning"}}
	u.RawQuery = q.Encode()
	cfg, err := pgx.ParseConfig(u.String())
	if err != nil {
		return nil, errors.New("invalid PostgreSQL connection configuration")
	}
	// PGOPTIONS and service environment must not change the selected datasource.
	cfg.RuntimeParams = map[string]string{"application_name": "yearning"}
	cfg.User, cfg.Password, cfg.Database = c.Username, c.Password, c.Database
	if c.Schema != "" {
		cfg.RuntimeParams["search_path"] = `"` + strings.ReplaceAll(c.Schema, `"`, `""`) + `"`
	}
	cfg.Fallbacks = nil
	cfg.DialFunc = governance.Sockets.DialContext
	cfg.TLSConfig = nil
	if c.SSLMode == "disable" {
		if c.CA != "" || c.Cert != "" || c.Key != "" {
			return nil, errors.New("PostgreSQL TLS certificates require TLS mode")
		}
		return cfg, nil
	}
	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: c.Address, InsecureSkipVerify: c.SSLMode == "require"}
	if c.CA != "" {
		roots := x509.NewCertPool()
		if !roots.AppendCertsFromPEM([]byte(c.CA)) {
			return nil, errors.New("invalid PostgreSQL CA certificate")
		}
		tlsConfig.RootCAs = roots
	}
	if c.Cert != "" || c.Key != "" {
		pair, err := tls.X509KeyPair([]byte(c.Cert), []byte(c.Key))
		if err != nil {
			return nil, errors.New("invalid PostgreSQL client certificate/key pair")
		}
		tlsConfig.Certificates = []tls.Certificate{pair}
	}
	cfg.TLSConfig = tlsConfig
	return cfg, nil
}

// Open returns an owned pool. Cached callers retain it; other callers close it.
func Open(ctx context.Context, c Config) (*sql.DB, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cfg, err := Parse(c)
	if err != nil {
		return nil, err
	}
	db := sql.OpenDB(stdlib.GetConnector(*cfg))
	db.SetConnMaxIdleTime(time.Minute)
	db.SetConnMaxLifetime(3 * time.Minute)
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(0)
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, &connectionError{cause: err}
	}
	return db, nil
}

func Acquire(ctx context.Context, c Config) (*sqlpool.Lease, error) {
	encoded, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	key := fmt.Sprintf("postgres|%x", sha256.Sum256(encoded))
	return sqlpool.Acquire(ctx, key, func() (*sql.DB, error) { return Open(ctx, c) })
}

type connectionError struct{ cause error }

func (e *connectionError) Error() string {
	return "PostgreSQL connection failed; check database, credentials, TLS and network"
}
func (e *connectionError) Unwrap() error { return e.cause }
