package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"engine/api"
	"engine/internal/rediscmd"
)

// This suite requires a dedicated six-node cluster. Every endpoint must be
// loopback, and cleanup touches only this run's random keys.
func TestRedisClusterLiveIntegration(t *testing.T) {
	address := os.Getenv("YEARNING_REDIS_CLUSTER_TEST_ADDR")
	if address == "" {
		t.Skip("set YEARNING_REDIS_CLUSTER_TEST_ADDR for the real six-node cluster suite")
	}
	addrs := strings.Split(address, ",")
	if len(addrs) != 6 {
		t.Fatal("six cluster seed endpoints are required")
	}
	for _, addr := range addrs {
		if err := redisLiveAddress(addr); err != nil {
			t.Fatal(err)
		}
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	id := hex.EncodeToString(nonce[:])
	prefix := "yearning:redis-cluster-test:" + id + ":"
	source := &api.DataSource{SourceID: "redis-cluster-" + id, Kind: "redis",
		Password:   os.Getenv("YEARNING_REDIS_CLUSTER_TEST_PASSWORD"),
		Connection: &api.ConnectionConfig{Kind: "redis", Redis: &api.RedisConnectionConfig{Address: address, Mode: "cluster"}},
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	client, err := connectRedisDB(ctx, source, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	var keys []string
	t.Cleanup(func() {
		if os.Getenv("YEARNING_KEEP_TEST_DATA") == "1" {
			t.Logf("retained cluster fixture prefix=%s", prefix)
			return
		}
		cleanup, stop := context.WithTimeout(context.Background(), 15*time.Second)
		defer stop()
		for _, key := range keys {
			if err := client.Del(cleanup, key).Err(); err != nil {
				t.Errorf("exact-key cleanup: %v", err)
			}
		}
	})
	slots, err := client.ClusterSlots(ctx).Result()
	if err != nil {
		t.Fatal(err)
	}
	t.Run("TopologyAndCoverage", func(t *testing.T) {
		info, err := client.ClusterInfo(ctx).Result()
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"cluster_state:ok", "cluster_slots_assigned:16384", "cluster_slots_ok:16384", "cluster_known_nodes:6", "cluster_size:3"} {
			if !strings.Contains(info, want+"\r\n") {
				t.Fatalf("cluster topology missing %s", want)
			}
		}
		masters := make(map[string]bool)
		covered := make([]bool, 16384)
		for _, slot := range slots {
			if len(slot.Nodes) != 2 {
				t.Fatalf("slot range needs one primary and one replica, got %d nodes", len(slot.Nodes))
			}
			masters[slot.Nodes[0].ID] = true
			for n := slot.Start; n <= slot.End; n++ {
				if n < 0 || n >= len(covered) || covered[n] {
					t.Fatal("invalid or overlapping slot ownership")
				}
				covered[n] = true
			}
		}
		if len(masters) != 3 || slices.Contains(covered, false) {
			t.Fatal("three primaries must cover every hash slot")
		}
	})
	if t.Failed() {
		return
	}
	t.Run("AuthenticationAndDB0", func(t *testing.T) {
		if source.Password == "" {
			t.Fatal("authenticated cluster test requires a password")
		}
		bad := *source
		for _, password := range []string{"", source.Password + "wrong"} {
			bad.Password = password
			if c, err := connectRedisDB(ctx, &bad, 0); err == nil {
				c.Close()
				t.Fatal("unauthenticated or wrong-password connection succeeded")
			}
		}
		if c, err := connectRedisDB(ctx, source, 2); err == nil {
			c.Close()
			t.Fatal("cluster accepted DB2")
		}
	})
	e := NewEngine()
	rules := &api.AuditRole{RedisRules: api.RedisRules{RedisKeyPrefix: prefix}}
	execute := func(t *testing.T, sql string) *api.ExecReply {
		t.Helper()
		reply, err := e.Exec(ctx, &api.ExecRequest{Source: source, RuleSet: rules, Order: &api.Order{
			Sql: sql, DataBase: "db0", SourceId: source.SourceID, WorkId: "cluster-" + id,
		}})
		if err != nil || reply == nil {
			t.Fatalf("cluster engine execution unavailable: %v", err)
		}
		return reply
	}
	var firstKeys []string
	t.Run("SameSlotWritesOnEveryPrimary", func(t *testing.T) {
		visited := make(map[string]bool)
		for n := 0; len(visited) < 3 && n < 256; n++ {
			base := fmt.Sprintf("%s{%s-%d}:", prefix, id, n)
			first, second := base+"first", base+"second"
			slot, err := client.ClusterKeySlot(ctx, first).Result()
			if err != nil {
				t.Fatal(err)
			}
			owner := ""
			for _, span := range slots {
				if slot >= int64(span.Start) && slot <= int64(span.End) {
					owner = span.Nodes[0].ID
				}
			}
			if owner == "" || visited[owner] {
				continue
			}
			visited[owner] = true
			keys = append(keys, first, second)
			firstKeys = append(firstKeys, first)
			sql := fmt.Sprintf("MSET %s one %s two", first, second)
			check, err := e.Check(ctx, &api.CheckRequest{Source: source, RuleSet: rules, Sql: sql, Schema: "db0", Mode: "write"})
			if err != nil || check == nil || !check.Ok || len(check.Records) != 1 || check.Records[0].Level != 0 {
				t.Fatalf("ordinary cluster audit rejected: %+v %v", check, err)
			}
			for _, key := range []string{first, second} {
				if n, err := client.Exists(ctx, key).Result(); err != nil || n != 0 {
					t.Fatal("audit changed the fixture or random key collision")
				}
			}
			reply := execute(t, sql)
			if !reply.Ok || reply.ExecutionState != "succeeded" || !reply.AffectedKnown || reply.Affected != 2 {
				t.Fatalf("same-slot execution failed: %+v", reply)
			}
			var plan rediscmd.RecoveryPlan
			if err := json.Unmarshal([]byte(reply.RecoveryPlan), &plan); err != nil || !plan.RequiresManualApproval || plan.DB != 0 || !slices.Equal(plan.Keys, []string{first, second}) || len(plan.Pre) != 2 || len(plan.Post) != 2 {
				t.Fatal("cluster recovery plan lost its images or manual-approval requirement")
			}
			if got, err := client.Get(ctx, first).Result(); err != nil || got != "one" {
				t.Fatal("cluster write did not reach its primary")
			}
		}
		if len(visited) != 3 {
			t.Fatal("did not exercise all three primary nodes")
		}
	})
	if len(firstKeys) != 3 || t.Failed() {
		return
	}
	t.Run("CrossSlotRejectedBeforeWrite", func(t *testing.T) {
		reply := execute(t, "DEL "+firstKeys[0]+" "+firstKeys[1])
		if reply.Ok || reply.ExecutionState != "not_started" || !reply.AffectedKnown || reply.Affected != 0 {
			t.Fatalf("cross-slot result must confirm no execution: %+v", reply)
		}
		for _, key := range firstKeys[:2] {
			if got, err := client.Get(ctx, key).Result(); err != nil || got != "one" {
				t.Fatal("cross-slot rejection changed an existing key")
			}
		}
	})
	t.Run("WrongTypePreservesValue", func(t *testing.T) {
		reply := execute(t, "HSET "+firstKeys[0]+" field value")
		if reply.Ok || reply.ExecutionState != "not_started" || !reply.AffectedKnown || reply.Affected != 0 {
			t.Fatalf("wrong-type result: %+v", reply)
		}
		if got, err := client.Get(ctx, firstKeys[0]).Result(); err != nil || got != "one" {
			t.Fatal("wrong-type operation changed the value")
		}
	})
	t.Run("ConcurrentSingleAttemptWrites", func(t *testing.T) {
		key := prefix + "{" + id + "-counter}:value"
		keys = append(keys, key)
		if err := client.Set(ctx, key, 0, 0).Err(); err != nil {
			t.Fatal(err)
		}
		var succeeded atomic.Int64
		var wg sync.WaitGroup
		for range 24 {
			wg.Go(func() {
				reply, err := e.Exec(ctx, &api.ExecRequest{Source: source, RuleSet: rules, Order: &api.Order{
					Sql: "INCR " + key, DataBase: "db0", SourceId: source.SourceID, WorkId: "cluster-" + id,
				}})
				if err != nil || reply == nil {
					t.Error("concurrent cluster execution unavailable")
					return
				}
				switch reply.ExecutionState {
				case "succeeded":
					if !reply.Ok || !reply.AffectedKnown || reply.Affected != 1 {
						t.Errorf("confirmed increment has inconsistent outcome")
					}
					succeeded.Add(1)
				case "not_started":
					if reply.Ok || !reply.AffectedKnown || reply.Affected != 0 {
						t.Error("conflicted increment has inconsistent outcome")
					}
				default:
					t.Errorf("healthy cluster returned unconfirmed increment state=%s", reply.ExecutionState)
				}
			})
		}
		wg.Wait()
		if value, err := client.Get(ctx, key).Int64(); err != nil || succeeded.Load() == 0 || value != succeeded.Load() {
			t.Fatalf("counter=%d confirmed=%d err=%v; possible replay or lost result", value, succeeded.Load(), err)
		}
	})
}
