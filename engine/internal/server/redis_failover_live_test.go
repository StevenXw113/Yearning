package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"engine/api"
	"engine/internal/rediscmd"
	"github.com/redis/go-redis/v9"
)

// Explicit opt-in: briefly stop one primary in this dedicated Compose project.
func TestRedisClusterFailoverLive(t *testing.T) {
	if os.Getenv("YEARNING_COMPOSE_FAULT_TESTS") != "1" {
		t.Skip("set YEARNING_COMPOSE_FAULT_TESTS=1 in the isolated Compose directory")
	}
	project, err := exec.Command("docker", "compose", "config", "--format", "json").Output()
	if err != nil || !strings.Contains(string(project), `"name": "yearning-source-validation"`) {
		t.Fatal("fault injection requires the dedicated source-validation Compose project")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	password := os.Getenv("YEARNING_REDIS_CLUSTER_TEST_PASSWORD")
	if password == "" {
		t.Fatal("dedicated cluster credentials required")
	}
	source := &api.DataSource{Kind: "redis", Password: password, Connection: &api.ConnectionConfig{Kind: "redis",
		Redis: &api.RedisConnectionConfig{Address: "127.0.0.1:17001,127.0.0.1:17002,127.0.0.1:17003,127.0.0.1:17004,127.0.0.1:17005,127.0.0.1:17006", Mode: "cluster"}}}
	client, err := connectRedisDB(ctx, source, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	slots, err := client.ClusterSlots(ctx).Result()
	if err != nil || len(slots) == 0 || len(slots[0].Nodes) != 2 {
		t.Fatal("primary and replica topology required")
	}
	span := slots[0]
	oldAddr, replicaAddr := span.Nodes[0].Addr, span.Nodes[1].Addr
	host, port, err := net.SplitHostPort(oldAddr)
	n, _ := strconv.Atoi(port)
	if err != nil || host != "127.0.0.1" || n < 17001 || n > 17006 {
		t.Fatal("unexpected primary endpoint; refusing to stop any container")
	}
	service := fmt.Sprintf("cluster%d", n-17000)
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	prefix := "yearning:redis-failover-test:" + hex.EncodeToString(nonce[:])
	key := ""
	for i := 0; i < 256; i++ {
		candidate := fmt.Sprintf("%s:%d", prefix, i)
		slot, err := client.ClusterKeySlot(ctx, candidate).Result()
		if err != nil {
			t.Fatal(err)
		}
		if slot >= int64(span.Start) && slot <= int64(span.End) {
			key = candidate
			break
		}
	}
	if key == "" {
		t.Fatal("could not choose primary's key")
	}
	t.Cleanup(func() {
		restore, stop := context.WithTimeout(context.Background(), 45*time.Second)
		defer stop()
		if output, err := exec.CommandContext(restore, "docker", "compose", "start", "--wait", service).CombinedOutput(); err != nil {
			t.Errorf("restore %s: %v %s", service, err, output)
		}
		restored, err := connectRedisDB(restore, source, 0)
		if err != nil {
			t.Error("connect restored cluster for fixture cleanup")
			return
		}
		defer restored.Close()
		for {
			if err := restored.Del(restore, key).Err(); err == nil {
				return
			}
			if restore.Err() != nil {
				t.Error("failed to remove this failover fixture after restoring the primary")
				return
			}
			time.Sleep(200 * time.Millisecond)
		}
	})
	if out, err := rediscmd.Execute(ctx, client, "SET "+key+" 0"); err != nil || out.State != rediscmd.StateSucceeded {
		t.Fatalf("seed write: %s %v", out.State, err)
	}
	replica := redis.NewClient(&redis.Options{Addr: replicaAddr, Password: password, MaxRetries: -1})
	defer replica.Close()
	conn := replica.Conn()
	defer conn.Close()
	if err := conn.ReadOnly(ctx).Err(); err != nil {
		t.Fatal(err)
	}
	synced := false
	for range 30 {
		if value, err := conn.Get(ctx, key).Result(); err == nil && value == "0" {
			synced = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !synced {
		t.Fatal("seed write did not replicate; refusing fault injection")
	}
	if output, err := exec.CommandContext(ctx, "docker", "compose", "stop", "-t", "1", service).CombinedOutput(); err != nil {
		t.Fatalf("stop dedicated primary: %v %s", err, output)
	}
	out, err := rediscmd.Execute(ctx, client, "INCR "+key)
	if err == nil || out.State != rediscmd.StateNotStarted || !out.AffectedKnown || out.Affected != 0 {
		t.Fatalf("unreachable primary should fail before submission: state=%s known=%t err=%v", out.State, out.AffectedKnown, err)
	}
	promoted := false
	for range 80 {
		current, err := replica.ClusterSlots(ctx).Result()
		if err == nil {
			for _, s := range current {
				if s.Start == span.Start && len(s.Nodes) > 0 && s.Nodes[0].Addr == replicaAddr {
					if info, err := replica.ClusterInfo(ctx).Result(); err == nil && strings.Contains(info, "cluster_state:ok") {
						promoted = true
					}
				}
			}
		}
		if promoted {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if !promoted {
		t.Fatal("replica did not become primary with healthy slot coverage")
	}
	if value, err := replica.Get(ctx, key).Result(); err != nil || value != "0" {
		t.Fatal("failed write was replayed or fixture lost during promotion")
	}
	freshSource := *source
	freshConnection := *source.Connection
	freshRedis := *source.Connection.Redis
	freshRedis.Address = replicaAddr
	freshConnection.Redis = &freshRedis
	freshSource.Connection = &freshConnection
	fresh, err := connectRedisDB(ctx, &freshSource, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.Close()
	if out, err := rediscmd.Execute(ctx, fresh, "INCR "+key); err != nil || out.State != rediscmd.StateSucceeded || out.Affected != 1 {
		t.Fatalf("new operation after promotion: %s %v", out.State, err)
	}
	if value, err := fresh.Get(ctx, key).Result(); err != nil || value != "1" {
		t.Fatal("promoted primary did not receive exactly one new increment")
	}
	t.Logf("stopped=%s promoted=%s fixture=%s; failed increment not replayed", oldAddr, replicaAddr, key)
}
