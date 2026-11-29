package mongoconn

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/x/mongo/driver/dns"
)

func TestURIAddresses(t *testing.T) {
	tests := []struct {
		name string
		cfg  Config
		want string
	}{
		{"hostname", Config{Address: "mongo", Port: 27018}, "mongodb://mongo:27018/?authSource=admin"},
		{"default port", Config{Address: "127.0.0.1"}, "mongodb://127.0.0.1:27017/?authSource=admin"},
		{"IPv6", Config{Address: "::1", Port: 27018}, "mongodb://[::1]:27018/?authSource=admin"},
		{"bracketed IPv6", Config{Address: "[::1]"}, "mongodb://[::1]:27017/?authSource=admin"},
		{"seeds", Config{Address: "mongo1:27017,mongo2:27018", Port: 9999}, "mongodb://mongo1:27017,mongo2:27018/?authSource=admin"},
		{"seed default ports", Config{Address: " mongo1, mongo2:27018 ", Port: 27019}, "mongodb://mongo1:27019,mongo2:27018/?authSource=admin"},
		{"URI", Config{Address: "mongodb://u:p@mongo1:27017,mongo2:27018/app?authSource=accounts&replicaSet=rs0", Port: 9999}, "mongodb://u:p@mongo1:27017,mongo2:27018/app?authSource=accounts&replicaSet=rs0"},
		{"SRV", Config{Address: "mongodb+srv://u:p@cluster.example.test/app?authSource=accounts&replicaSet=rs0", Port: 9999}, "mongodb+srv://u:p@cluster.example.test/app?authSource=accounts&replicaSet=rs0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := URI(tt.cfg)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Fatalf("URI = %q, want %q", got, tt.want)
			}
			if !strings.HasPrefix(got, "mongodb+srv://") {
				opts, err := BuildOptions(tt.cfg)
				if err != nil {
					t.Fatal(err)
				}
				if err := opts.Validate(); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestBuildOptionsAuth(t *testing.T) {
	tests := []struct {
		name                            string
		cfg                             Config
		user, password, authDB, replica string
		auth                            bool
	}{
		{name: "no auth", cfg: Config{Address: "localhost"}},
		{name: "structured", cfg: Config{Address: "localhost", Username: "u@:/%", Password: "p@:/%", AuthDB: "users"}, user: "u@:/%", password: "p@:/%", authDB: "users", auth: true},
		{name: "URI auth preserved", cfg: Config{Address: "mongodb://uri:old@localhost/app?authSource=accounts&replicaSet=rs0"}, user: "uri", password: "old", authDB: "accounts", replica: "rs0", auth: true},
		{name: "URI database default", cfg: Config{Address: "mongodb://uri:old@localhost/app"}, user: "uri", password: "old", authDB: "app", auth: true},
		{name: "structured override", cfg: Config{Address: "mongodb://uri:old@localhost/app?authSource=accounts&replicaSet=rs0", Username: "new", Password: "new-pass", AuthDB: "admin"}, user: "new", password: "new-pass", authDB: "admin", replica: "rs0", auth: true},
		{name: "username replaces URI password", cfg: Config{Address: "mongodb://uri:old@localhost/?authSource=accounts", Username: "new"}, user: "new", authDB: "accounts", auth: true},
		{name: "password uses URI username", cfg: Config{Address: "mongodb://uri:old@localhost/?authSource=accounts", Password: "new-pass"}, user: "uri", password: "new-pass", authDB: "accounts", auth: true},
		{name: "authDB case insensitive override", cfg: Config{Address: "mongodb://uri:old@localhost/?AUTHSOURCE=accounts&replicaSet=rs0", AuthDB: "admin"}, user: "uri", password: "old", authDB: "admin", replica: "rs0", auth: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts, err := BuildOptions(tt.cfg)
			if err != nil {
				t.Fatal(err)
			}
			if (opts.Auth != nil) != tt.auth {
				t.Fatalf("auth configured = %v, want %v", opts.Auth != nil, tt.auth)
			}
			if tt.auth && (opts.Auth.Username != tt.user || opts.Auth.Password != tt.password || opts.Auth.AuthSource != tt.authDB) {
				t.Fatal("credentials or authSource not applied as expected")
			}
			if tt.replica != "" && (opts.ReplicaSet == nil || *opts.ReplicaSet != tt.replica) {
				t.Fatal("replicaSet lost")
			}
			if !tt.auth && strings.Contains(opts.GetURI(), "@") {
				t.Fatal("empty userinfo generated")
			}
			if opts.RetryWrites == nil || *opts.RetryWrites {
				t.Fatal("retryWrites must be disabled")
			}
		})
	}
	opts, err := BuildOptions(Config{Address: "mongodb://localhost/?retryWrites=true"})
	if err != nil {
		t.Fatal(err)
	}
	if opts.RetryWrites == nil || *opts.RetryWrites {
		t.Fatal("URI must not reenable retryWrites")
	}
	opts, err = BuildOptions(Config{Address: "mongo1:27017,mongo2:27018"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(opts.Hosts, []string{"mongo1:27017", "mongo2:27018"}) {
		t.Fatalf("hosts = %v", opts.Hosts)
	}
}

func TestInvalidConfigDoesNotExposeSecrets(t *testing.T) {
	const secret = "SENTINEL-password"
	tests := []struct {
		name string
		cfg  Config
		want string
	}{
		{"empty address", Config{}, "address"},
		{"password only", Config{Address: "localhost", Password: secret}, "username required"},
		{"empty URI username", Config{Address: "mongodb://:" + secret + "@localhost/"}, "username required"},
		{"empty userinfo", Config{Address: "mongodb://@localhost/"}, "username required"},
		{"bad scheme", Config{Address: "https://u:" + secret + "@localhost/"}, "address"},
		{"invalid port", Config{Address: "localhost", Port: 65536}, "port"},
		{"negative port", Config{Address: "localhost", Port: -1}, "port"},
		{"invalid seed", Config{Address: "localhost:27017,"}, "address"},
		{"bad URI", Config{Address: "mongodb://u:" + secret + "@localhost:bad/"}, ""},
		{"bad query", Config{Address: "mongodb://u:" + secret + "@localhost/?replicaSet=%zz"}, ""},
		{"bad option", Config{Address: "mongodb://u:" + secret + "@localhost/?maxPoolSize=" + secret}, ""},
		{"invalid CA", Config{Address: "localhost", CA: secret}, "CA"},
		{"cert without key", Config{Address: "localhost", Cert: secret}, "key"},
		{"key without cert", Config{Address: "localhost", Key: secret}, "certificate"},
		{"bad keypair", Config{Address: "localhost", Cert: secret, Key: secret}, "certificate"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := BuildOptions(tt.cfg)
			if err == nil {
				t.Fatal("expected error")
			}
			if strings.Contains(err.Error(), secret) {
				t.Fatal("error exposed credentials or PEM material")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %q, want %q", err, tt.want)
			}
		})
	}
}

func TestStrictTLS(t *testing.T) {
	cert, key := testCertificate(t)
	for _, cfg := range []Config{
		{Address: "localhost", CA: cert},
		{Address: "localhost", Cert: cert, Key: key},
		{Address: "localhost", CA: cert, Cert: cert, Key: key},
		{Address: "mongodb://localhost/?tls=true"},
	} {
		opts, err := BuildOptions(cfg)
		if err != nil {
			t.Fatal(err)
		}
		tc := opts.TLSConfig
		if tc == nil || tc.InsecureSkipVerify || tc.MinVersion < tls.VersionTLS12 || tc.VerifyPeerCertificate != nil || tc.VerifyConnection != nil {
			t.Fatal("strict TLS validation not configured")
		}
		if cfg.CA != "" {
			pair, err := tls.X509KeyPair([]byte(cert), []byte(key))
			if err != nil {
				t.Fatal(err)
			}
			leaf, err := x509.ParseCertificate(pair.Certificate[0])
			if err != nil {
				t.Fatal(err)
			}
			if _, err := leaf.Verify(x509.VerifyOptions{Roots: tc.RootCAs, DNSName: "localhost"}); err != nil {
				t.Fatal(err)
			}
			if _, err := leaf.Verify(x509.VerifyOptions{Roots: tc.RootCAs, DNSName: "wrong.example"}); err == nil {
				t.Fatal("hostname mismatch accepted")
			}
		}
		if cfg.Cert != "" && len(tc.Certificates) != 1 {
			t.Fatal("client certificate not installed")
		}
	}
	for _, option := range []string{"tlsInsecure", "sslInsecure", "tlsAllowInvalidCertificates", "tlsAllowInvalidHostnames"} {
		t.Run(option, func(t *testing.T) {
			if _, err := BuildOptions(Config{Address: "mongodb://localhost/?" + option + "=true"}); err == nil {
				t.Fatal("insecure URI accepted")
			}
		})
	}
	if _, err := BuildOptions(Config{Address: "mongodb://localhost/?tls=false", CA: cert}); err == nil {
		t.Fatal("contradictory TLS settings accepted")
	}
}

func testCertificate(t *testing.T) (string, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test CA"}, DNSNames: []string{"localhost"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth}}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}))
}

func TestOpenAlreadyCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	// An already-canceled request must not even perform SRV discovery.
	client, err := Open(ctx, Config{Address: "mongodb+srv://cluster.example.test/"})
	if client != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("client = %v, error = %v", client, err)
	}
}

func TestOpenDeadlineAndCleanup(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	closed := make(chan struct{}, 4)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() { defer conn.Close(); _, _ = io.Copy(io.Discard, conn); closed <- struct{}{} }()
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	client, err := Open(ctx, Config{Address: listener.Addr().String(), Username: "test", Password: "SENTINEL-password"})
	if client != nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("client = %v, error = %v", client, err)
	}
	if strings.Contains(err.Error(), "SENTINEL-password") {
		t.Fatal("password leaked")
	}
	if time.Since(start) > 3*time.Second {
		t.Fatal("caller deadline ignored")
	}
	select {
	case <-closed:
	case <-time.After(3 * time.Second):
		t.Fatal("failed ping left connection open")
	}
}

func TestURIStructuredEscaping(t *testing.T) {
	got, err := URI(Config{Address: "localhost", Username: "u@:/%", Password: "p@:/%", AuthDB: "a b"})
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(got)
	if err != nil {
		t.Fatal(err)
	}
	password, _ := u.User.Password()
	if u.User.Username() != "u@:/%" || password != "p@:/%" || u.Query().Get("authSource") != "a b" {
		t.Fatal("credentials were not escaped correctly")
	}
}

// Use the driver's DNS seam only in tests; never query external DNS.
func TestBuildOptionsSRV(t *testing.T) {
	previous := dns.DefaultResolver
	dns.DefaultResolver = &dns.Resolver{
		LookupTXT: func(host string) ([]string, error) { return []string{"authSource=txtdb&replicaSet=txt-rs"}, nil },
		LookupSRV: func(service, proto, host string) (string, []*net.SRV, error) {
			if service != "mongodb" || proto != "tcp" || host != "cluster.example.test" {
				t.Error("unexpected SRV lookup")
			}
			return "", []*net.SRV{{Target: "node.example.test.", Port: 27018}}, nil
		},
	}
	t.Cleanup(func() { dns.DefaultResolver = previous })
	opts, err := BuildOptions(Config{Address: "mongodb+srv://uri:old@cluster.example.test/app?authSource=uri-db&replicaSet=uri-rs", Password: "new", AuthDB: "structured-db"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(opts.Hosts, []string{"node.example.test:27018"}) || opts.TLSConfig == nil || opts.TLSConfig.InsecureSkipVerify || opts.TLSConfig.MinVersion < tls.VersionTLS12 {
		t.Fatal("SRV discovery or strict TLS not applied")
	}
	if opts.Auth == nil || opts.Auth.Username != "uri" || opts.Auth.Password != "new" || opts.Auth.AuthSource != "structured-db" || opts.ReplicaSet == nil || *opts.ReplicaSet != "uri-rs" {
		t.Fatal("SRV auth or replicaSet precedence lost")
	}
}

func TestOpenCancellationDuringDiscovery(t *testing.T) {
	previous := dns.DefaultResolver
	started, release, finished := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var unblock sync.Once
	dns.DefaultResolver = &dns.Resolver{
		LookupTXT: func(string) ([]string, error) { close(started); <-release; return nil, nil },
		LookupSRV: func(string, string, string) (string, []*net.SRV, error) {
			defer close(finished)
			return "", []*net.SRV{{Target: "node.example.test.", Port: 27017}}, nil
		},
	}
	t.Cleanup(func() {
		unblock.Do(func() { close(release) })
		select {
		case <-finished:
		case <-time.After(time.Second):
			t.Error("discovery did not finish")
		}
		dns.DefaultResolver = previous
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		client, err := Open(ctx, Config{Address: "mongodb+srv://cluster.example.test/"})
		if client != nil {
			_ = Close(ctx, client)
			result <- errors.New("canceled discovery returned a client")
			return
		}
		result <- err
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("discovery did not start")
	}
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("discovery ignored caller cancellation")
	}
	unblock.Do(func() { close(release) })
}
