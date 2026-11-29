package redisconn

import (
	"context"
	"strings"
	"testing"
)

func TestExplicitModeAndOptions(t *testing.T) {
	for _, mode := range []string{"standalone", "proxy", "cluster"} {
		opts, err := BuildOptions(Config{Address: "localhost:6379", Mode: mode, DB: 0, Password: "secret"})
		if err != nil {
			t.Fatal(err)
		}
		if opts.MaxRetries != -1 || !opts.ContextTimeoutEnabled || opts.Password != "secret" {
			t.Fatalf("unsafe options: %+v", opts)
		}
	}
	for _, cfg := range []Config{
		{Address: "localhost"}, {Address: "localhost", Mode: "guess"},
		{Address: "a,b", Mode: "proxy"}, {Address: "localhost", Mode: "cluster", DB: 1},
		{Address: "localhost", Mode: "standalone", DB: -1}, {Address: "localhost", Mode: "proxy", CA: "invalid"},
		{Address: "localhost", Mode: "proxy", Cert: "invalid"},
	} {
		if _, err := BuildOptions(cfg); err == nil {
			t.Fatalf("invalid config accepted: %+v", cfg)
		}
	}
}

func TestRedisSeedsAndTLS(t *testing.T) {
	opts, err := BuildOptions(Config{Address: "[::1]:6379,host:6380", Mode: "cluster"})
	if err != nil || len(opts.Addrs) != 2 || opts.Addrs[1] != "host:6380" {
		t.Fatalf("%+v %v", opts, err)
	}
	opts, err = BuildOptions(Config{Address: "rediss://localhost:6380", Mode: "standalone"})
	if err != nil || opts.TLSConfig == nil || opts.TLSConfig.InsecureSkipVerify {
		t.Fatalf("TLS: %+v %v", opts, err)
	}
	if _, err = BuildOptions(Config{Address: "redis://u:secret@localhost", Mode: "standalone"}); err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatal("URI credentials must be rejected without exposure")
	}
}

func TestCanceledOpen(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if c, err := Open(ctx, Config{Address: "localhost", Mode: "standalone"}); err == nil || c != nil {
		t.Fatal("canceled open accepted")
	}
}
