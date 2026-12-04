package model

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"Yearning-go/src/lib/enc"
	"engine/api"
)

func TestRedisClusterMetadataLive(t *testing.T) {
	address := os.Getenv("YEARNING_REDIS_CLUSTER_TEST_ADDR")
	if address == "" {
		t.Skip("set YEARNING_REDIS_CLUSTER_TEST_ADDR for real cluster metadata coverage")
	}
	for _, addr := range strings.Split(address, ",") {
		host, _, err := net.SplitHostPort(addr)
		if err != nil || (host != "127.0.0.1" && host != "::1") {
			t.Fatal("live cluster endpoints must be literal loopback addresses")
		}
	}
	password := os.Getenv("YEARNING_REDIS_CLUSTER_TEST_PASSWORD")
	if password == "" {
		t.Fatal("cluster metadata test requires authentication")
	}
	source := &CoreDataSource{Password: enc.Encrypt(C.General.SecretKey, password),
		Connection: &api.ConnectionConfig{Kind: "redis", Redis: &api.RedisConnectionConfig{Address: address, Mode: "cluster"}},
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	client, err := source.ConnectRedisContext(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	prefix := "yearning:redis-metadata-test:" + hex.EncodeToString(nonce[:]) + ":"
	var keys []string
	t.Cleanup(func() {
		if os.Getenv("YEARNING_KEEP_TEST_DATA") == "1" {
			t.Logf("retained metadata fixture prefix=%s", prefix)
			return
		}
		cleanup, stop := context.WithTimeout(context.Background(), time.Second*15)
		defer stop()
		for _, key := range keys {
			if err := client.Del(cleanup, key).Err(); err != nil {
				t.Error(err)
			}
		}
	})
	for n := range 36 {
		key := fmt.Sprintf("%s%d", prefix, n)
		keys = append(keys, key)
		if err := client.Set(ctx, key, "metadata-canary", 0).Err(); err != nil {
			t.Fatal(err)
		}
	}
	dbs, err := source.RedisDatabasesResult(ctx)
	if err != nil || !slices.Equal(dbs.Names, []string{"db0"}) || dbs.Source != "cluster" {
		t.Fatalf("cluster database metadata: %+v %v", dbs, err)
	}
	result, err := source.RedisScanKeysResult(ctx, 0, prefix+"*", 100)
	if err != nil || result.Source != "cluster_scan" || result.NodesTotal != 3 || result.NodesScanned != 3 || result.Truncated {
		t.Fatalf("cluster metadata must cover all primaries: %+v %v", result, err)
	}
	slices.Sort(keys)
	slices.Sort(result.Names)
	if !slices.Equal(keys, result.Names) {
		t.Fatal("cluster metadata omitted or added fixture keys")
	}
	if c, err := source.ConnectRedisContext(ctx, 2); err == nil {
		c.Close()
		t.Fatal("cluster metadata connection accepted DB2")
	}
	if c, err := source.ConnectRedisWithContext(ctx, password+"wrong", 0); err == nil {
		c.Close()
		t.Fatal("wrong-password connection succeeded")
	}
}
