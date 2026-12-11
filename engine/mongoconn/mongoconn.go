// Package mongoconn builds and opens MongoDB connections shared by the model and engine.
package mongoconn

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"engine/governance"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

const (
	// Timeout bounds connection establishment, including discovery and ping.
	Timeout = 15 * time.Second
	// CleanupTimeout bounds cleanup even when the request has already ended.
	CleanupTimeout = 5 * time.Second
)

// Config accepts a hostname/IP, comma-separated seeds, or a complete MongoDB URI.
// Port is the default for bare hosts (zero means 27017); a URI owns its ports.
// Nonempty Username replaces both URI credentials, including an empty Password.
// Password alone overrides the password only when the URI supplies a username.
// Nonempty AuthDB overrides authSource; other URI options are preserved.
// CA, Cert and Key contain PEM data, not file paths. Cert and Key must be paired.
type Config struct {
	Address  string
	Port     int
	Username string
	Password string
	AuthDB   string
	CA       string
	Cert     string
	Key      string
}

// URI normalizes addresses and credentials without discovery or network access.
// The returned URI contains credentials and must not be logged.
func URI(cfg Config) (string, error) {
	address := strings.TrimSpace(cfg.Address)
	if address == "" {
		return "", errors.New("mongodb address is required")
	}
	var u *url.URL
	if strings.Contains(address, "://") {
		var err error
		u, err = url.Parse(address)
		if err != nil || (u.Scheme != "mongodb" && u.Scheme != "mongodb+srv") || u.Host == "" || u.Fragment != "" || u.Opaque != "" {
			return "", errors.New("invalid mongodb address or URI")
		}
	} else {
		if strings.ContainsAny(address, "/?@#") {
			return "", errors.New("invalid mongodb address")
		}
		port := cfg.Port
		if port == 0 {
			port = 27017
		}
		if port < 1 || port > 65535 {
			return "", errors.New("mongodb port must be between 1 and 65535")
		}
		seeds := strings.Split(address, ",")
		for i, seed := range seeds {
			seed = strings.TrimSpace(seed)
			if seed == "" || strings.ContainsAny(seed, " \t\r\n") {
				return "", errors.New("invalid mongodb seed address")
			}
			bare := strings.TrimSuffix(strings.TrimPrefix(seed, "["), "]")
			switch {
			case net.ParseIP(bare) != nil:
				seeds[i] = net.JoinHostPort(bare, strconv.Itoa(port))
			case !strings.Contains(seed, ":"):
				seeds[i] = net.JoinHostPort(seed, strconv.Itoa(port))
			default:
				host, p, err := net.SplitHostPort(seed)
				n, portErr := strconv.Atoi(p)
				if err != nil || host == "" || portErr != nil || n < 1 || n > 65535 {
					return "", errors.New("invalid mongodb seed address or port")
				}
				seeds[i] = seed
			}
		}
		u = &url.URL{Scheme: "mongodb", Host: strings.Join(seeds, ","), Path: "/", RawQuery: "authSource=admin"}
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return "", errors.New("invalid mongodb URI query")
	}
	if cfg.Username != "" {
		u.User = url.UserPassword(cfg.Username, cfg.Password)
	} else if cfg.Password != "" {
		if u.User == nil || u.User.Username() == "" {
			return "", errors.New("mongodb username required when a password is supplied")
		}
		u.User = url.UserPassword(u.User.Username(), cfg.Password)
	}
	if u.User != nil && u.User.Username() == "" {
		return "", errors.New("mongodb username required when URI contains user info")
	}
	if authDB := strings.TrimSpace(cfg.AuthDB); authDB != "" {
		for key := range query {
			if strings.EqualFold(key, "authSource") {
				delete(query, key)
			}
		}
		query.Set("authSource", authDB)
		u.RawQuery = query.Encode()
	}
	for key, values := range query {
		key = strings.ToLower(key)
		for _, value := range values {
			switch key {
			case "tlsinsecure", "sslinsecure", "tlsallowinvalidcertificates", "tlsallowinvalidhostnames":
				if value != "false" {
					return "", errors.New("mongodb TLS requires certificate and hostname validation")
				}
			case "tls", "ssl":
				if value == "false" && (cfg.CA != "" || cfg.Cert != "" || cfg.Key != "") {
					return "", errors.New("mongodb TLS cannot be disabled when certificates are configured")
				}
			}
		}
	}
	return u.String(), nil
}

// BuildOptions validates configuration without connecting to MongoDB. The driver
// resolves DNS for mongodb+srv URIs; URI can be used to inspect those offline.
// Retryable writes are always disabled, including when enabled in the URI.
func BuildOptions(cfg Config) (*options.ClientOptions, error) {
	uri, err := URI(cfg)
	if err != nil {
		return nil, err
	}
	opts := options.Client().ApplyURI(uri).
		SetDialer(governance.Sockets).
		SetMaxPoolSize(4).
		SetMinPoolSize(0).
		SetConnectTimeout(Timeout).
		SetServerSelectionTimeout(Timeout).
		SetRetryWrites(false)
	// Driver validation errors may include URI credentials or TLS file contents.
	if err := opts.Validate(); err != nil {
		return nil, errors.New("invalid mongodb URI or client options")
	}
	if (cfg.Cert == "") != (cfg.Key == "") {
		return nil, errors.New("mongodb client certificate and key must be supplied together")
	}
	tc := opts.TLSConfig
	if tc == nil && (cfg.CA != "" || cfg.Cert != "") {
		tc = &tls.Config{}
	}
	if tc != nil {
		tc = tc.Clone()
		tc.MinVersion = tls.VersionTLS12
		tc.InsecureSkipVerify = false
		if cfg.CA != "" {
			roots := x509.NewCertPool()
			if !roots.AppendCertsFromPEM([]byte(cfg.CA)) {
				return nil, errors.New("invalid mongodb CA certificate PEM")
			}
			tc.RootCAs = roots
		}
		if cfg.Cert != "" {
			cert, err := tls.X509KeyPair([]byte(cfg.Cert), []byte(cfg.Key))
			if err != nil {
				return nil, errors.New("invalid mongodb client certificate or key PEM")
			}
			tc.Certificates = []tls.Certificate{cert}
		}
		opts.SetTLSConfig(tc)
	}
	return opts, nil
}

// Open connects and pings within the caller's context and a maximum Timeout.
// The caller owns the returned client and must disconnect it (or call Close).
// Failed pings close the client with a separate, bounded cleanup context.
func Open(ctx context.Context, cfg Config) (*mongo.Client, error) {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	type result struct {
		opts *options.ClientOptions
		err  error
	}
	ready := make(chan result, 1)
	// ApplyURI performs synchronous SRV/TXT discovery without a context API.
	// Buffer the result so cancellation never strands a sender or creates a client.
	go func() {
		opts, err := BuildOptions(cfg)
		ready <- result{opts, err}
	}()
	var opts *options.ClientOptions
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case r := <-ready:
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if r.err != nil {
			return nil, r.err
		}
		opts = r.opts
	}
	if deadline, ok := ctx.Deadline(); ok {
		opts.SetConnectTimeout(time.Until(deadline))
	}
	client, err := mongo.Connect(opts)
	if err != nil {
		if client != nil {
			_ = Close(ctx, client)
		}
		return nil, operationError(ctx, "connect")
	}
	if err := client.Ping(ctx, nil); err != nil {
		_ = Close(ctx, client)
		return nil, operationError(ctx, "ping")
	}
	if err := ctx.Err(); err != nil {
		_ = Close(ctx, client)
		return nil, err
	}
	return client, nil
}

// Close disconnects using a bounded context independent of request cancellation.
func Close(ctx context.Context, client *mongo.Client) error {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), CleanupTimeout)
	defer cancel()
	if err := client.Disconnect(cleanup); err != nil {
		return operationError(cleanup, "disconnect")
	}
	return nil
}

func operationError(ctx context.Context, operation string) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("mongodb %s failed: %w", operation, err)
	}
	// Server and driver errors can contain credentials; do not expose them.
	return fmt.Errorf("mongodb %s failed", operation)
}
