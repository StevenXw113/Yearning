package personal

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"Yearning-go/src/i18n"
	"Yearning-go/src/model"
	"engine/api"
)

func TestRedisClusterQueryLive(t *testing.T) {
	address := os.Getenv("YEARNING_REDIS_CLUSTER_TEST_ADDR")
	if address == "" {
		t.Skip("set YEARNING_REDIS_CLUSTER_TEST_ADDR for real cluster queries")
	}
	for _, addr := range strings.Split(address, ",") {
		host, _, err := net.SplitHostPort(addr)
		if err != nil || (host != "127.0.0.1" && host != "::1") {
			t.Fatal("live cluster endpoints must be literal loopback addresses")
		}
	}
	i18n.MakeBuild(i18n.CN)
	source := &model.CoreDataSource{Connection: &api.ConnectionConfig{Kind: "redis", Redis: &api.RedisConnectionConfig{Address: address, Mode: "cluster"}}}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	client, err := source.ConnectRedisWithContext(ctx, os.Getenv("YEARNING_REDIS_CLUSTER_TEST_PASSWORD"), 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	key := "yearning:redis-query-test:" + hex.EncodeToString(nonce[:]) + ":email"
	if err := client.Set(ctx, key, "cluster-query-canary", 0).Err(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if os.Getenv("YEARNING_KEEP_TEST_DATA") == "1" {
			t.Logf("retained query fixture key=%s", key)
			return
		}
		cleanup, stop := context.WithTimeout(context.Background(), time.Second*10)
		defer stop()
		if err := client.Del(cleanup, key).Err(); err != nil {
			t.Error(err)
		}
	})
	getClient := func(int) (model.RedisConn, error) { return client, nil }
	query, err := runRedisCommand(getClient, "db0", "GET "+key, "")
	if err != nil || query == nil || len(query.Data) != 1 || query.Data[0]["value"] != "cluster-query-canary" {
		t.Fatalf("cluster GET did not produce its value: %v", err)
	}
	query, err = runRedisCommand(getClient, "db0", "GET "+key, "email")
	encoded, _ := json.Marshal(query)
	if err != nil || strings.Contains(string(encoded), "cluster-query-canary") {
		t.Fatal("cluster query bypassed value masking")
	}
	for _, command := range []string{"SET " + key + " changed", "SCAN 0 COUNT 10"} {
		if _, err := runRedisCommand(getClient, "db0", command, ""); err == nil {
			t.Fatalf("unsafe or incomplete cluster query accepted: %s", command)
		}
	}
	if value, err := client.Get(ctx, key).Result(); err != nil || value != "cluster-query-canary" {
		t.Fatal("query-page write rejection changed the canary")
	}
}
