package rediscmd_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"engine/internal/rediscmd"

	"github.com/redis/go-redis/v9"
)

func redisIntegrationAddress(addr string) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("expected 127.0.0.1:port or [::1]:port: %w", err)
	}
	if host != "127.0.0.1" && host != "::1" {
		return fmt.Errorf("only literal 127.0.0.1 or [::1] is allowed")
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return fmt.Errorf("port must be numeric and between 1 and 65535")
	}
	return nil
}

func TestRedisIntegrationAddress(t *testing.T) {
	for _, addr := range []string{"127.0.0.1:6379", "[::1]:6379"} {
		if err := redisIntegrationAddress(addr); err != nil {
			t.Errorf("%q rejected: %v", addr, err)
		}
	}
	for _, addr := range []string{
		"", "localhost:6379", "127.0.0.2:6379", "0.0.0.0:6379", "192.0.2.1:6379",
		"[::]:6379", "[::ffff:127.0.0.1]:6379", "[::1%lo]:6379", "::1:6379",
		"redis://127.0.0.1:6379", "user:password@127.0.0.1:6379",
		"127.0.0.1", "127.0.0.1:0", "127.0.0.1:65536", "127.0.0.1:redis",
	} {
		if err := redisIntegrationAddress(addr); err == nil {
			t.Errorf("unsafe or malformed address %q accepted", addr)
		}
	}
}

// Opt in against an explicitly chosen local Redis 7+ instance. Only randomly
// namespaced keys are changed; credentials are read from the test environment.
func TestRedisLuaIntegration(t *testing.T) {
	addr := os.Getenv("YEARNING_REDIS_TEST_ADDR")
	if addr == "" {
		t.Skip("set YEARNING_REDIS_TEST_ADDR to 127.0.0.1:port or [::1]:port to run real Redis Lua tests")
	}
	if err := redisIntegrationAddress(addr); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	client := redis.NewClient(&redis.Options{
		Addr: addr, Password: os.Getenv("YEARNING_REDIS_TEST_PASSWORD"), DB: 0, MaxRetries: -1,
		DialTimeout: 2 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second,
		ContextTimeoutEnabled: true,
	})
	t.Cleanup(func() { _ = client.Close() })
	info, err := client.Info(ctx, "server").Result()
	if err != nil {
		t.Fatalf("INFO server on opted-in local Redis: %v", err)
	}
	version := ""
	for _, line := range strings.Split(info, "\n") {
		if value, ok := strings.CutPrefix(strings.TrimSpace(line), "redis_version:"); ok {
			version = value
			break
		}
	}
	major, err := strconv.Atoi(strings.SplitN(version, ".", 2)[0])
	if err != nil || major < 7 {
		t.Fatalf("Redis >=7 required for PEXPIRETIME; INFO reported %q", version)
	}
	t.Logf("executing Lua against Redis %s, DB 0", version)
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	prefix := "yearning:redis-lua-test:" + hex.EncodeToString(nonce[:]) + ":"
	var keys []string
	key := func(name string) string {
		k := prefix + name
		keys = append(keys, k)
		return k
	}
	t.Cleanup(func() {
		if os.Getenv("YEARNING_KEEP_TEST_DATA") == "1" {
			t.Logf("retained Redis prefix=%s", prefix)
			return
		}
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		if len(keys) > 0 {
			if err := client.Del(cleanupCtx, keys...).Err(); err != nil {
				t.Errorf("cleanup of this test's exact keys failed (prefix %s): %v", prefix, err)
			}
		}
	})
	do := func(t *testing.T, args ...interface{}) {
		t.Helper()
		if err := client.Do(ctx, args...).Err(); err != nil {
			t.Fatalf("%s fixture command: %v", args[0], err)
		}
	}
	checkPlan := func(t *testing.T, out rediscmd.Outcome, k string, complete bool) rediscmd.RecoveryPlan {
		t.Helper()
		var plan rediscmd.RecoveryPlan
		if err := json.Unmarshal([]byte(out.RecoveryPlan), &plan); err != nil {
			t.Fatalf("decode recovery candidate: %v", err)
		}
		if plan.Kind != "redis" || plan.Mode != "manual_review" || plan.DB != 0 || !plan.RequiresManualApproval || len(plan.Keys) != 1 || plan.Keys[0] != k || len(plan.Pre) != 1 {
			t.Fatalf("invalid manual candidate: %+v", plan)
		}
		if (len(plan.Post) == 1) != complete || (!complete && len(plan.Post) != 0) {
			t.Fatalf("unexpected post-image count: %d", len(plan.Post))
		}
		return plan
	}

	t.Run("five_types", func(t *testing.T) {
		for _, tc := range []struct {
			typ    string
			seed   []interface{}
			change string
		}{
			{"string", []interface{}{"SET", "", "binary\x00\xff"}, "SET %s changed"},
			{"list", []interface{}{"RPUSH", "", "one", "two"}, "RPUSH %s three"},
			{"set", []interface{}{"SADD", "", "one", "two"}, "SADD %s three"},
			{"hash", []interface{}{"HSET", "", "one", "1", "two", "2"}, "HSET %s three 3"},
			{"zset", []interface{}{"ZADD", "", "1", "one", "2", "two"}, "ZADD %s 3 three"},
		} {
			t.Run(tc.typ, func(t *testing.T) {
				k := key("types:" + tc.typ)
				tc.seed[1] = k
				do(t, tc.seed...)
				snaps, err := rediscmd.Capture(ctx, client, []string{k})
				if err != nil || len(snaps) != 1 {
					t.Fatalf("capture: snapshots=%d err=%v", len(snaps), err)
				}
				s := snaps[0]
				dump, err := client.Dump(ctx, k).Result()
				if err != nil || s.Type != tc.typ || !s.Exists || s.ExpiresAtMS != -1 || string(s.Dump) != dump || s.Fingerprint == "" {
					t.Fatalf("capture mismatch: %+v, direct DUMP error=%v", s, err)
				}
				out, err := rediscmd.Execute(ctx, client, fmt.Sprintf(tc.change, k))
				if err != nil || out.State != rediscmd.StateSucceeded || !out.AffectedKnown || out.Affected != 1 {
					t.Fatalf("execute: %+v err=%v", out, err)
				}
				checkPlan(t, out, k, true)
				if err := rediscmd.ValidateRecovery(ctx, client, out.RecoveryPlan); err != nil {
					t.Fatalf("read-only post-image validation: %v", err)
				}
			})
		}
	})

	t.Run("budget_rejections", func(t *testing.T) {
		for _, typ := range []string{"list", "set", "hash", "zset"} {
			t.Run(typ, func(t *testing.T) {
				k := key("budget:" + typ)
				var args []interface{}
				switch typ {
				case "list":
					args = []interface{}{"RPUSH", k, "one", "two", "three"}
				case "set":
					args = []interface{}{"SADD", k, "one", "two", "three"}
				case "hash":
					args = []interface{}{"HSET", k, "one", "1", "two", "2", "three", "3"}
				case "zset":
					args = []interface{}{"ZADD", k, "1", "one", "2", "two", "3", "three"}
				}
				do(t, args...)
				_, err := rediscmd.CaptureWithOptions(ctx, client, []string{k}, rediscmd.SnapshotLimits{MaxItems: 2})
				if err == nil || !strings.Contains(err.Error(), "item limit") {
					t.Fatalf("expected cardinality budget refusal, got %v", err)
				}
				// One oversized element exercises each collection's server-side scan/index path.
				do(t, "DEL", k)
				large := strings.Repeat("x", 64)
				switch typ {
				case "list":
					args = []interface{}{"RPUSH", k, large}
				case "set":
					args = []interface{}{"SADD", k, large}
				case "hash":
					args = []interface{}{"HSET", k, "field", large}
				case "zset":
					args = []interface{}{"ZADD", k, "1", large}
				}
				do(t, args...)
				_, err = rediscmd.CaptureWithOptions(ctx, client, []string{k}, rediscmd.SnapshotLimits{MaxValueBytes: 32})
				if err == nil || !strings.Contains(err.Error(), "value byte limit") {
					t.Fatalf("expected element byte refusal, got %v", err)
				}
			})
		}
		k := key("budget:string")
		large := strings.Repeat("x", 64)
		do(t, "SET", k, large)
		out, err := rediscmd.ExecuteWithOptions(ctx, client, "SET "+k+" small", rediscmd.ExecuteOptions{Limits: rediscmd.SnapshotLimits{MaxValueBytes: 32}})
		if err == nil || !strings.Contains(err.Error(), "value byte limit") || out.State != rediscmd.StateNotStarted || !out.AffectedKnown || out.Affected != 0 {
			t.Fatalf("expected pre-write byte refusal: %+v err=%v", out, err)
		}
		if value, err := client.Get(ctx, k).Result(); err != nil || value != large {
			t.Fatalf("preflight refusal changed value: %q err=%v", value, err)
		}
		do(t, "SET", k, "x")
		_, err = rediscmd.CaptureWithOptions(ctx, client, []string{k}, rediscmd.SnapshotLimits{MaxValueBytes: 1})
		if err == nil || !strings.Contains(err.Error(), "serialized value byte limit") {
			t.Fatalf("expected DUMP byte refusal, got %v", err)
		}
		other := key("budget:aggregate")
		do(t, "SET", other, "x")
		var limit int64
		for _, candidate := range []string{k, other} {
			dump, err := client.Dump(ctx, candidate).Result()
			if err != nil {
				t.Fatal(err)
			}
			limit = max(limit, int64(len(candidate)+1+len(dump)))
		}
		limits := rediscmd.SnapshotLimits{MaxBytes: limit}
		for _, candidate := range []string{k, other} {
			if _, err := rediscmd.CaptureWithOptions(ctx, client, []string{candidate}, limits); err != nil {
				t.Fatalf("single key should fit aggregate budget: %v", err)
			}
		}
		if _, err := rediscmd.CaptureWithOptions(ctx, client, []string{k, other}, limits); err == nil || !strings.Contains(err.Error(), "total byte limit") {
			t.Fatalf("expected shared aggregate refusal, got %v", err)
		}
	})

	t.Run("absolute_expiry", func(t *testing.T) {
		k := key("expiry")
		do(t, "SET", k, "before", "PX", "60000")
		expiry, err := client.Do(ctx, "PEXPIRETIME", k).Int64()
		if err != nil || expiry <= 0 {
			t.Fatalf("fixture expiry: %d err=%v", expiry, err)
		}
		snaps, err := rediscmd.Capture(ctx, client, []string{k})
		if err != nil || len(snaps) != 1 || snaps[0].ExpiresAtMS != expiry {
			t.Fatalf("absolute expiry capture: %+v err=%v", snaps, err)
		}
		out, err := rediscmd.Execute(ctx, client, "SET "+k+" after KEEPTTL")
		if err != nil || out.State != rediscmd.StateSucceeded || !out.AffectedKnown || out.Affected != 1 {
			t.Fatalf("write with TTL: %+v err=%v", out, err)
		}
		plan := checkPlan(t, out, k, true)
		if plan.Pre[0].ExpiresAtMS != expiry || plan.Post[0].ExpiresAtMS != expiry {
			t.Fatalf("candidate changed absolute expiry: %+v", plan)
		}
		if actual, err := client.Do(ctx, "PEXPIRETIME", k).Int64(); err != nil || actual != expiry {
			t.Fatalf("write renewed expiry: got %d want %d err=%v", actual, expiry, err)
		}
		missing := key("missing")
		snaps, err = rediscmd.Capture(ctx, client, []string{missing})
		if err != nil || len(snaps) != 1 || snaps[0].Exists || snaps[0].Type != "none" || snaps[0].ExpiresAtMS != -2 {
			t.Fatalf("absent snapshot: %+v err=%v", snaps, err)
		}
	})

	t.Run("default_snapshot_limits", func(t *testing.T) {
		t.Run("keys_1000_and_1001", func(t *testing.T) {
			var targets []string
			var command strings.Builder
			command.WriteString("MSET")
			for i := 0; i <= rediscmd.MaxSnapshotKeys; i++ {
				k := key(fmt.Sprintf("key-limit:%d", i))
				targets = append(targets, k)
				fmt.Fprintf(&command, " %s v", k)
			}
			out, err := rediscmd.Execute(ctx, client, command.String())
			if err == nil || !strings.Contains(err.Error(), "key limit") || out.State != rediscmd.StateNotStarted || !out.AffectedKnown || out.Affected != 0 {
				t.Fatalf("1001-key command accepted: state=%s affected=%d err=%v", out.State, out.Affected, err)
			}
			if exists, err := client.Exists(ctx, targets...).Result(); err != nil || exists != 0 {
				t.Fatalf("key-limit refusal wrote %d keys: %v", exists, err)
			}
			last := strings.LastIndex(command.String(), " "+targets[len(targets)-1]+" v")
			out, err = rediscmd.Execute(ctx, client, command.String()[:last])
			if err != nil || out.State != rediscmd.StateSucceeded || !out.AffectedKnown || out.Affected != rediscmd.MaxSnapshotKeys {
				t.Fatalf("1000-key boundary: state=%s affected=%d err=%v", out.State, out.Affected, err)
			}
		})
		t.Run("items_10000_and_10001", func(t *testing.T) {
			k := key("item-limit")
			args := []interface{}{"RPUSH", k}
			for i := 0; i < rediscmd.MaxSnapshotItems; i++ {
				args = append(args, "v")
			}
			do(t, args...)
			if _, err := rediscmd.Capture(ctx, client, []string{k}); err != nil {
				t.Fatalf("10000-item boundary: %v", err)
			}
			do(t, "RPUSH", k, "v")
			out, err := rediscmd.Execute(ctx, client, "DEL "+k)
			if err == nil || !strings.Contains(err.Error(), "item limit") || out.State != rediscmd.StateNotStarted || !out.AffectedKnown || out.Affected != 0 {
				t.Fatalf("10001-item write accepted: %+v err=%v", out, err)
			}
			if length, err := client.LLen(ctx, k).Result(); err != nil || length != rediscmd.MaxSnapshotItems+1 {
				t.Fatalf("item refusal changed list: len=%d err=%v", length, err)
			}
		})
		t.Run("value_1MiB_and_over", func(t *testing.T) {
			k := key("value-limit")
			value := strings.Repeat("x", rediscmd.MaxSnapshotValueBytes)
			do(t, "SET", k, value)
			if _, err := rediscmd.Capture(ctx, client, []string{k}); err != nil {
				t.Fatalf("1MiB compressible value boundary: %v", err)
			}
			do(t, "APPEND", k, "x")
			out, err := rediscmd.Execute(ctx, client, "SET "+k+" small")
			if err == nil || !strings.Contains(err.Error(), "value byte limit") || out.State != rediscmd.StateNotStarted || !out.AffectedKnown || out.Affected != 0 {
				t.Fatalf("over-1MiB write accepted: %+v err=%v", out, err)
			}
			if length, err := client.StrLen(ctx, k).Result(); err != nil || length != rediscmd.MaxSnapshotValueBytes+1 {
				t.Fatalf("value refusal changed string: len=%d err=%v", length, err)
			}
		})
		t.Run("total_16MiB", func(t *testing.T) {
			value := make([]byte, 512<<10)
			if _, err := rand.Read(value); err != nil {
				t.Fatal(err)
			}
			var targets []string
			for i := 0; i < 17; i++ {
				k := key(fmt.Sprintf("total-limit:%d", i))
				targets = append(targets, k)
				do(t, "SET", k, value)
			}
			if _, err := rediscmd.Capture(ctx, client, targets[:15]); err != nil {
				t.Fatalf("below-16MiB capture: %v", err)
			}
			out, err := rediscmd.Execute(ctx, client, "DEL "+strings.Join(targets, " "))
			if err == nil || !strings.Contains(err.Error(), "total byte limit") || out.State != rediscmd.StateNotStarted || !out.AffectedKnown || out.Affected != 0 {
				t.Fatalf("over-16MiB write accepted: state=%s affected=%d err=%v", out.State, out.Affected, err)
			}
			if exists, err := client.Exists(ctx, targets...).Result(); err != nil || exists != int64(len(targets)) {
				t.Fatalf("total refusal removed keys: exists=%d err=%v", exists, err)
			}
		})
	})

	t.Run("post_budget_failure_is_partial", func(t *testing.T) {
		k := key("post-limit")
		do(t, "SET", k, "old")
		large := strings.Repeat("x", 128)
		out, err := rediscmd.ExecuteWithOptions(ctx, client, "SET "+k+" "+large, rediscmd.ExecuteOptions{Limits: rediscmd.SnapshotLimits{MaxValueBytes: 32}})
		if err == nil || !strings.Contains(err.Error(), "value byte limit") || out.State != rediscmd.StatePartial || out.AffectedKnown {
			t.Fatalf("expected committed write with unavailable post-image: %+v err=%v", out, err)
		}
		if value, err := client.Get(ctx, k).Result(); err != nil || value != large {
			t.Fatalf("partial must retain actual write: %q err=%v", value, err)
		}
		checkPlan(t, out, k, false)
		if err := rediscmd.ValidateRecovery(ctx, client, out.RecoveryPlan); err == nil {
			t.Fatal("candidate without post-image must not validate")
		}
	})

	t.Run("reviewed_recovery_restores_binary_and_absolute_expiry", func(t *testing.T) {
		k := key("reviewed-recovery")
		original := "binary\x00\xff"
		do(t, "SET", k, original, "PX", 60000)
		expiry, err := client.Do(ctx, "PEXPIRETIME", k).Int64()
		if err != nil {
			t.Fatal(err)
		}
		out, err := rediscmd.Execute(ctx, client, "SET "+k+" changed")
		if err != nil || out.State != rediscmd.StateSucceeded {
			t.Fatalf("write before reviewed recovery: %+v err=%v", out, err)
		}
		commands, err := rediscmd.PlanCommands(out.RecoveryPlan)
		if err != nil || len(commands) != 1 || commands[0][0] != "RESTORE" || commands[0][1] != k {
			t.Fatalf("invalid restore candidate: commands=%v err=%v", commands, err)
		}
		if err := rediscmd.ValidateRecovery(ctx, client, out.RecoveryPlan); err != nil {
			t.Fatal(err)
		}
		// Explicit replay of this isolated fixture only; separate validation and
		// execution do not provide a concurrent-safe recovery API.
		do(t, commands[0]...)
		if value, err := client.Get(ctx, k).Result(); err != nil || value != original {
			t.Fatalf("reviewed RESTORE lost binary data: value=%q err=%v", value, err)
		}
		if actual, err := client.Do(ctx, "PEXPIRETIME", k).Int64(); err != nil || actual != expiry {
			t.Fatalf("reviewed RESTORE renewed TTL: got=%d want=%d err=%v", actual, expiry, err)
		}
		if err := rediscmd.ValidateRecovery(ctx, client, out.RecoveryPlan); err == nil {
			t.Fatal("restored state must invalidate the old post-image")
		}
	})

	t.Run("copy_rejects_unsupported_source_before_write", func(t *testing.T) {
		source := key("copy:stream")
		do(t, "XADD", source, "*", "field", "value")
		for _, existing := range []bool{false, true} {
			t.Run(fmt.Sprintf("destination_exists_%t", existing), func(t *testing.T) {
				destination := key(fmt.Sprintf("copy:destination:%t", existing))
				if existing {
					do(t, "SET", destination, "original", "PX", 60000)
				}
				before, err := client.Dump(ctx, destination).Result()
				if err != nil && err != redis.Nil {
					t.Fatal(err)
				}
				expiry, err := client.Do(ctx, "PEXPIRETIME", destination).Int64()
				if err != nil {
					t.Fatal(err)
				}
				out, err := rediscmd.Execute(ctx, client, fmt.Sprintf("COPY %s %s REPLACE", source, destination))
				if err == nil || !strings.Contains(err.Error(), "unsupported snapshot type") || out.State != rediscmd.StateNotStarted || !out.AffectedKnown || out.Affected != 0 || out.RecoveryPlan != "" {
					t.Fatalf("unsupported source was submitted: %+v err=%v", out, err)
				}
				after, err := client.Dump(ctx, destination).Result()
				if err != nil && err != redis.Nil || after != before {
					t.Fatalf("refusal changed destination: before=%q after=%q err=%v", before, after, err)
				}
				if afterExpiry, err := client.Do(ctx, "PEXPIRETIME", destination).Int64(); err != nil || afterExpiry != expiry {
					t.Fatalf("refusal changed destination expiry: got=%d want=%d err=%v", afterExpiry, expiry, err)
				}
			})
		}
	})

	t.Run("copy_preserves_source_and_snapshots_destination_only", func(t *testing.T) {
		source, destination := key("copy:string"), key("copy:string-destination")
		do(t, "SET", source, "binary\x00\xff", "PX", 60000)
		sourceDump, err := client.Dump(ctx, source).Result()
		if err != nil {
			t.Fatal(err)
		}
		expiry, err := client.Do(ctx, "PEXPIRETIME", source).Int64()
		if err != nil {
			t.Fatal(err)
		}
		out, err := rediscmd.Execute(ctx, client, fmt.Sprintf("COPY %s %s", source, destination))
		if err != nil || out.State != rediscmd.StateSucceeded || !out.AffectedKnown || out.Affected != 1 {
			t.Fatalf("supported COPY: %+v err=%v", out, err)
		}
		plan := checkPlan(t, out, destination, true)
		if plan.Pre[0].Exists || plan.Post[0].ExpiresAtMS != expiry {
			t.Fatalf("incorrect destination candidate: %+v", plan)
		}
		for _, candidate := range []string{source, destination} {
			if dump, err := client.Dump(ctx, candidate).Result(); err != nil || dump != sourceDump {
				t.Fatalf("COPY data for %q: dump=%q err=%v", candidate, dump, err)
			}
			if actual, err := client.Do(ctx, "PEXPIRETIME", candidate).Int64(); err != nil || actual != expiry {
				t.Fatalf("COPY expiry for %q: got=%d want=%d err=%v", candidate, actual, expiry, err)
			}
		}
		out, err = rediscmd.Execute(ctx, client, fmt.Sprintf("COPY %s %s", source, destination))
		if err != nil || out.State != rediscmd.StateSucceeded || !out.AffectedKnown || out.Affected != 0 {
			t.Fatalf("COPY existing destination no-op: %+v err=%v", out, err)
		}
	})

	t.Run("hash_field_expiry_rejected_before_write", func(t *testing.T) {
		source, destination := key("copy:hash-expiry"), key("copy:hash-expiry-destination")
		do(t, "HSET", source, "field", "original")
		err := client.Do(ctx, "HPEXPIRE", source, 60000, "FIELDS", 1, "field").Err()
		if err != nil && strings.Contains(strings.ToLower(err.Error()), "unknown command") {
			t.Skip("hash field expiry requires Redis 7.4+")
		}
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range []string{fmt.Sprintf("COPY %s %s", source, destination), "HSET " + source + " field changed"} {
			out, err := rediscmd.Execute(ctx, client, line)
			if err == nil || !strings.Contains(err.Error(), "hash field expiry") || out.State != rediscmd.StateNotStarted || !out.AffectedKnown || out.Affected != 0 || out.RecoveryPlan != "" {
				t.Fatalf("unverified field expiry accepted: %+v err=%v", out, err)
			}
		}
		if exists, err := client.Exists(ctx, destination).Result(); err != nil || exists != 0 {
			t.Fatalf("COPY created destination on rejection: exists=%d err=%v", exists, err)
		}
		if value, err := client.HGet(ctx, source, "field").Result(); err != nil || value != "original" {
			t.Fatalf("rejection changed expiring field: value=%q err=%v", value, err)
		}
	})

	t.Run("conditional_set_zero_changes", func(t *testing.T) {
		for _, condition := range []string{"NX", "XX"} {
			t.Run(condition, func(t *testing.T) {
				k := key("conditional:" + condition)
				if condition == "NX" {
					do(t, "SET", k, "original")
				}
				out, err := rediscmd.Execute(ctx, client, "SET "+k+" changed "+condition)
				if err != nil || out.State != rediscmd.StateSucceeded || !out.AffectedKnown || out.Affected != 0 {
					t.Fatalf("conditional no-op: %+v err=%v", out, err)
				}
				plan := checkPlan(t, out, k, true)
				if plan.Pre[0].Fingerprint != plan.Post[0].Fingerprint {
					t.Fatal("conditional no-op changed fingerprint")
				}
				value, err := client.Get(ctx, k).Result()
				if condition == "NX" && (err != nil || value != "original") {
					t.Fatalf("NX changed existing value: %q err=%v", value, err)
				}
				if condition == "XX" && err != redis.Nil {
					t.Fatalf("XX created absent key: %q err=%v", value, err)
				}
			})
		}
	})
}
