package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"engine/api"
	"engine/internal/rediscmd"

	"github.com/redis/go-redis/v9"
)

func redisLiveAddress(addr string) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("expected 127.0.0.1:port or [::1]:port: %w", err)
	}
	if host != "127.0.0.1" && host != "::1" {
		return fmt.Errorf("only literal 127.0.0.1 or [::1] is allowed")
	}
	if port == "" || strings.Trim(port, "0123456789") != "" {
		return fmt.Errorf("port must contain decimal digits only")
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return fmt.Errorf("port must be between 1 and 65535")
	}
	return nil
}

func TestRedisLiveAddress(t *testing.T) {
	for _, addr := range []string{"127.0.0.1:16379", "[::1]:16379"} {
		if err := redisLiveAddress(addr); err != nil {
			t.Errorf("%q rejected: %v", addr, err)
		}
	}
	for _, addr := range []string{
		"", "localhost:16379", "127.0.0.2:16379", "0.0.0.0:16379", "192.0.2.1:16379",
		"[::]:16379", "[::ffff:127.0.0.1]:16379", "[::1%lo]:16379", "::1:16379",
		"redis://127.0.0.1:16379", "user:password@127.0.0.1:16379", "127.0.0.1:16379,127.0.0.1:6379",
		"127.0.0.1", "127.0.0.1:", "127.0.0.1:0", "127.0.0.1:65536", "127.0.0.1:redis",
		"127.0.0.1:+16379", "127.0.0.1:-1", "127.0.0.1: 16379",
	} {
		if err := redisLiveAddress(addr); err == nil {
			t.Errorf("unsafe or malformed address %q accepted", addr)
		}
	}
}

// Opt in to a local Redis 7+ instance; only exact, randomly namespaced keys are deleted.
func TestRedisLiveIntegration(t *testing.T) {
	addr := os.Getenv("YEARNING_REDIS_TEST_ADDR")
	if addr == "" {
		t.Skip("set YEARNING_REDIS_TEST_ADDR to 127.0.0.1:port or [::1]:port to run real Redis engine tests")
	}
	if err := redisLiveAddress(addr); err != nil {
		t.Fatal(err)
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	id := hex.EncodeToString(nonce[:])
	prefix := "yearning:redis-engine-test:" + id + ":"
	source := &api.DataSource{
		SourceID: "redis-live-" + id, Kind: "redis", Password: os.Getenv("YEARNING_REDIS_TEST_PASSWORD"),
		Connection: &api.ConnectionConfig{Kind: "redis", Redis: &api.RedisConnectionConfig{Address: addr, Mode: "standalone"}},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	clients := make(map[int]redis.UniversalClient)
	for _, db := range []int{0, 2} {
		client, err := connectRedisDB(ctx, source, db)
		if err != nil {
			t.Fatalf("shared Redis connection for DB %d: %v", db, err)
		}
		clients[db] = client
		t.Cleanup(func() { _ = client.Close() })
	}
	info, err := clients[0].Info(ctx, "server").Result()
	if err != nil {
		t.Fatalf("INFO server: %v", err)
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
		t.Fatalf("Redis 7+ required; INFO reported %q", version)
	}
	t.Logf("real Redis %s via shared connection entry; isolated prefix=%s", version, prefix)

	var keys []string
	key := func(t *testing.T, name string) string {
		t.Helper()
		k := prefix + name
		for _, db := range []int{0, 2} {
			if count, err := clients[db].Exists(ctx, k).Result(); err != nil || count != 0 {
				t.Fatalf("cannot claim fresh key %q in DB %d: exists=%d err=%v", k, db, count, err)
			}
		}
		keys = append(keys, k)
		return k
	}
	t.Cleanup(func() {
		if os.Getenv("YEARNING_KEEP_TEST_DATA") == "1" {
			t.Logf("retained Redis prefix=%s", prefix)
			return
		}
		if len(keys) == 0 {
			return
		}
		// Clean both possible DBs so a routing regression cannot leave test keys behind.
		for _, db := range []int{2, 0} {
			cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
			if err := clients[db].Del(cleanup, keys...).Err(); err != nil {
				t.Errorf("exact-key cleanup in DB %d (prefix %s): %v", db, prefix, err)
			} else if count, err := clients[db].Exists(cleanup, keys...).Result(); err != nil || count != 0 {
				t.Errorf("cleanup verification in DB %d: remaining=%d err=%v", db, count, err)
			}
			stop()
		}
	})

	e := NewEngine()
	rules := func(limit int32) *api.AuditRole {
		return &api.AuditRole{RedisRules: api.RedisRules{RedisKeyPrefix: prefix, RedisMaxWriteKeys: limit}}
	}
	check := func(t *testing.T, command string, db int, policy *api.AuditRole, expectedDBARule string) *api.Record {
		t.Helper()
		reply, err := e.Check(ctx, &api.CheckRequest{Source: source, Sql: command, Schema: "db" + strconv.Itoa(db), Mode: "write", RuleSet: policy})
		wantRecords := 1
		if expectedDBARule != "" {
			wantRecords++
		}
		if err != nil || reply == nil || !reply.Ok || reply.Error != "" || len(reply.Records) != wantRecords || reply.Records[0] == nil {
			t.Fatalf("Engine.Check: reply=%+v err=%v", reply, err)
		}
		if reply.Records[0].RequiresDBAApproval {
			t.Fatal("ordinary audit finding was merged with mandatory approval")
		}
		if expectedDBARule != "" {
			approval := reply.Records[1]
			if approval == nil || !approval.RequiresDBAApproval || approval.Level != 1 || approval.RuleID != expectedDBARule {
				t.Fatal("mandatory DBA approval record missing or weakened")
			}
		}
		return reply.Records[0]
	}
	execute := func(t *testing.T, command string, db int, workID string, policy *api.AuditRole, approval *api.DBAApproval) *api.ExecReply {
		t.Helper()
		reply, err := e.Exec(ctx, &api.ExecRequest{Source: source, RuleSet: policy, DBAApproval: approval, Order: &api.Order{
			Sql: command, DataBase: "db" + strconv.Itoa(db), SourceId: source.SourceID, WorkId: workID,
		}})
		if err != nil || reply == nil {
			t.Fatalf("Engine.Exec: reply=%+v err=%v", reply, err)
		}
		return reply
	}
	outcome := func(t *testing.T, reply *api.ExecReply, ok bool, state string, affected uint64) {
		t.Helper()
		if reply.Ok != ok || reply.ExecutionState != state || !reply.AffectedKnown || reply.Affected != affected || reply.AffectUnit != "key" || len(reply.Records) != 1 || reply.Records[0] == nil {
			t.Fatalf("unexpected execution outcome: %+v", reply)
		}
		record := reply.Records[0]
		if record.ExecutionState != state || !record.AffectedKnown || record.Affected != affected || record.AffectUnit != "key" {
			t.Fatalf("record disagrees with outcome: %+v", record)
		}
	}
	recovery := func(t *testing.T, reply *api.ExecReply, db int, workID string, wantKeys ...string) rediscmd.RecoveryPlan {
		t.Helper()
		var plan struct {
			rediscmd.RecoveryPlan
			SourceID          string `json:"source_id"`
			SourceFingerprint string `json:"source_fingerprint"`
			Database          string `json:"database"`
			WorkID            string `json:"work_id"`
		}
		if err := json.Unmarshal([]byte(reply.RecoveryPlan), &plan); err != nil {
			t.Fatalf("decode bound recovery candidate: %v", err)
		}
		if plan.Kind != "redis" || plan.Mode != "manual_review" || !plan.RequiresManualApproval || plan.DB != db || plan.Database != "db"+strconv.Itoa(db) || plan.SourceID != source.SourceID || plan.WorkID != workID || len(plan.SourceFingerprint) != 64 || !slices.Equal(plan.Keys, wantKeys) || len(plan.Pre) != len(wantKeys) || len(plan.Post) != len(wantKeys) {
			t.Fatalf("invalid bound manual recovery candidate: %+v", plan)
		}
		for i, k := range wantKeys {
			if plan.Pre[i].Key != k || plan.Post[i].Key != k || plan.Pre[i].Fingerprint == "" || plan.Post[i].Fingerprint == "" {
				t.Fatalf("recovery images do not match key %q", k)
			}
		}
		return plan.RecoveryPlan
	}
	absent := func(t *testing.T, db int, names ...string) {
		t.Helper()
		if count, err := clients[db].Exists(ctx, names...).Result(); err != nil || count != 0 {
			t.Fatalf("DB %d expected absent keys %v: exists=%d err=%v", db, names, count, err)
		}
	}
	value := func(t *testing.T, db int, k, want string) {
		t.Helper()
		if got, err := clients[db].Get(ctx, k).Result(); err != nil || got != want {
			t.Fatalf("DB %d GET %q=%q, want %q: %v", db, k, got, want, err)
		}
	}

	t.Run("StringPreviewPaginationUsesSelectedDB", func(t *testing.T) {
		k := key(t, "preview:string")
		values := map[int]string{0: "short", 2: strings.Repeat("x", 4096) + "tail"}
		for db, value := range values {
			if err := clients[db].Set(ctx, k, value, time.Minute).Err(); err != nil {
				t.Fatal(err)
			}
		}
		for _, tc := range []struct {
			db           int
			cursor, want string
			more         bool
		}{
			{0, "", values[0], false},
			{2, "", values[2][:4096], true},
			{2, "4096", "tail", false},
		} {
			reply := e.Source(ctx, &api.SourceRequest{
				Version: api.DataSourceContractVersion, Operation: api.SourcePreview,
				Source: source, Actor: "preview-fixture", RuleSet: rules(0),
				Inspect: api.ObjectRequest{Database: "db" + strconv.Itoa(tc.db), Object: k, Tab: "preview", Cursor: tc.cursor},
			})
			if !reply.Ok || reply.Detail == nil || len(reply.Detail.Rows) != 1 {
				t.Fatalf("DB %d preview failed: %+v", tc.db, reply)
			}
			detail := reply.Detail
			if detail.Rows[0]["value"] != tc.want || detail.More != tc.more || (tc.more && detail.Cursor != "4096") {
				t.Fatalf("DB %d cursor %q returned incorrect preview or continuation", tc.db, tc.cursor)
			}
		}
	})

	t.Run("MSETCheckEstimateAndConfirmedNoOp", func(t *testing.T) {
		first, second := key(t, "mset:first"), key(t, "mset:second")
		command := fmt.Sprintf("MSET %s one %s two", first, second)
		record := check(t, command, 0, rules(0), "")
		if record.Level != 0 || record.Affected != 2 || record.AffectedKnown || record.AffectUnit != "key" {
			t.Fatalf("expected static estimate of two unconfirmed keys: %+v", record)
		}
		absent(t, 0, first, second)
		workID := "mset-" + id
		reply := execute(t, command, 0, workID, rules(0), nil)
		outcome(t, reply, true, "succeeded", 2)
		plan := recovery(t, reply, 0, workID, first, second)
		for i := range plan.Pre {
			if plan.Pre[i].Exists || plan.Pre[i].Type != "none" || plan.Pre[i].Fingerprint == plan.Post[i].Fingerprint {
				t.Fatalf("first MSET lost the absent pre-image or changed post-image: %+v", plan)
			}
		}
		value(t, 0, first, "one")
		value(t, 0, second, "two")
		reply = execute(t, command, 0, workID, rules(0), nil)
		outcome(t, reply, true, "succeeded", 0)
		plan = recovery(t, reply, 0, workID, first, second)
		for i := range plan.Pre {
			if !plan.Pre[i].Exists || plan.Pre[i].Fingerprint != plan.Post[i].Fingerprint {
				t.Fatalf("repeated MSET should preserve both images: %+v", plan)
			}
		}
		value(t, 0, first, "one")
		value(t, 0, second, "two")
	})

	t.Run("DB2SelectionAndScopedCleanupPreserveDB0", func(t *testing.T) {
		first, second := key(t, "db2:first"), key(t, "db2:second")
		bystander := key(t, "db2:bystander")
		if err := clients[0].MSet(ctx, first, "db0-one", second, "db0-two").Err(); err != nil {
			t.Fatal(err)
		}
		if err := clients[2].Set(ctx, bystander, "keep", 0).Err(); err != nil {
			t.Fatal(err)
		}
		command := fmt.Sprintf("MSET %s db2-one %s db2-two", first, second)
		record := check(t, command, 2, rules(0), "")
		if record.Level != 0 || record.Affected != 2 || record.AffectedKnown || record.AffectUnit != "key" {
			t.Fatalf("DB2 check estimate: %+v", record)
		}
		absent(t, 2, first, second)
		workID := "db2-" + id
		reply := execute(t, command, 2, workID, rules(0), nil)
		outcome(t, reply, true, "succeeded", 2)
		recovery(t, reply, 2, workID, first, second)
		value(t, 2, first, "db2-one")
		value(t, 2, second, "db2-two")
		value(t, 0, first, "db0-one")
		value(t, 0, second, "db0-two")
		if count, err := clients[2].Del(ctx, first, second).Result(); err != nil || count != 2 {
			t.Fatalf("exact DB2 fixture cleanup: deleted=%d err=%v", count, err)
		}
		absent(t, 2, first, second)
		value(t, 2, bystander, "keep")
		value(t, 0, first, "db0-one")
		value(t, 0, second, "db0-two")
	})

	t.Run("MaxWriteKeysRejectsBeforeWriting", func(t *testing.T) {
		first, second := key(t, "limited:first"), key(t, "limited:second")
		command := fmt.Sprintf("MSET %s one %s two", first, second)
		if record := check(t, command, 0, rules(0), ""); record.Level != 0 {
			t.Fatalf("unlimited two-key Check should pass: %+v", record)
		}
		policy := rules(1)
		record := check(t, command, 0, policy, "")
		if record.Level != 1 || record.Error == "" || record.Affected != 2 || record.AffectedKnown || record.AffectUnit != "key" {
			t.Fatalf("two-key Check should be blocked by max-write-keys=1: %+v", record)
		}
		absent(t, 0, first, second)
		reply := execute(t, command, 0, "limited-"+id, policy, nil)
		outcome(t, reply, false, "not_started", 0)
		if reply.Error != record.Error || reply.RecoveryPlan != "" {
			t.Fatalf("execution did not recheck the write-key limit: %+v", reply)
		}
		absent(t, 0, first, second)
		absent(t, 2, first, second)
	})

	t.Run("COPYStreamSourceRejectedBeforeDestinationChanges", func(t *testing.T) {
		for _, existing := range []bool{false, true} {
			t.Run(fmt.Sprintf("existing=%t", existing), func(t *testing.T) {
				src := key(t, fmt.Sprintf("copy:%t:source", existing))
				dst := key(t, fmt.Sprintf("copy:%t:destination", existing))
				if err := clients[0].Do(ctx, "XADD", src, "1-0", "field", "original").Err(); err != nil {
					t.Fatal(err)
				}
				before, err := clients[0].Dump(ctx, src).Result()
				if err != nil {
					t.Fatal(err)
				}
				if existing {
					if err := clients[0].Set(ctx, dst, "keep", 0).Err(); err != nil {
						t.Fatal(err)
					}
				}
				command := fmt.Sprintf("COPY %s %s REPLACE", src, dst)
				if record := check(t, command, 0, rules(0), "redis.key.overwrite"); record.Level != 0 {
					t.Fatalf("COPY should reach runtime source-type validation: %+v", record)
				}
				for _, approval := range []*api.DBAApproval{nil, {Approved: true}} {
					rejected := execute(t, command, 0, "copy-unapproved-"+id, rules(0), approval)
					if rejected.Ok || rejected.ExecutionState != "not_started" || rejected.Affected != 0 || !rejected.AffectedKnown || rejected.RecoveryPlan != "" || !strings.Contains(rejected.Error, "DBA") {
						t.Fatalf("COPY without complete approval was not rejected: %+v", rejected)
					}
					if existing {
						value(t, 0, dst, "keep")
					} else {
						absent(t, 0, dst)
					}
					if after, err := clients[0].Dump(ctx, src).Result(); err != nil || after != before {
						t.Fatal("unapproved COPY changed its stream source")
					}
				}
				reply := execute(t, command, 0, "copy-"+id, rules(0), &api.DBAApproval{Approved: true, Approver: "fixture-dba", Reason: "verify unsupported stream fails before mutation"})
				outcome(t, reply, false, "not_started", 0)
				if !strings.Contains(reply.Error, "unsupported snapshot type") || reply.RecoveryPlan != "" {
					t.Fatalf("stream source was not refused before submission: %+v", reply)
				}
				if existing {
					value(t, 0, dst, "keep")
				} else {
					absent(t, 0, dst)
				}
				if after, err := clients[0].Dump(ctx, src).Result(); err != nil || after != before {
					t.Fatalf("rejected COPY changed its stream source: %v", err)
				}
			})
		}
	})
}
