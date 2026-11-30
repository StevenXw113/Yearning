package rediscmd

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"testing"

	"github.com/redis/go-redis/v9"
)

func TestCaptureRejectsUnsupportedType(t *testing.T) {
	c := hookClient(t, testRedisHook{process: func(cmd redis.Cmder) error { return snapshotReply(cmd, "stream", "data") }})
	if _, err := Capture(context.Background(), c, []string{"s"}); err == nil {
		t.Fatal("unsupported snapshot type accepted")
	}
}

func TestPlanCommandsPreserveAbsoluteExpiryAndBinary(t *testing.T) {
	const expiry int64 = 1800000000123
	s := Snapshot{Key: "k", Type: "string", Exists: true, Dump: []byte{0, 255, 10, 34}, ExpiresAtMS: expiry}
	s.Fingerprint = fingerprint(true, s.Dump, expiry)
	plan := RecoveryPlan{Kind: "redis", Mode: "manual_review", DB: 3, Keys: []string{"k"}, Pre: []Snapshot{s}, RequiresManualApproval: true}
	data, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	commands, err := PlanCommands(string(data))
	want := [][]interface{}{{"RESTORE", "k", expiry, s.Dump, "REPLACE", "ABSTTL"}}
	if err != nil || !reflect.DeepEqual(commands, want) {
		t.Fatalf("commands=%#v err=%v", commands, err)
	}
}

func TestCaptureSnapshotLimits(t *testing.T) {
	for _, tc := range []struct {
		name, typ, dump string
		limits          SnapshotLimits
		keys            []string
	}{
		{name: "keys", typ: "string", dump: "v", keys: []string{"a", "b"}, limits: SnapshotLimits{MaxKeys: 1}},
		{name: "raw string bytes", typ: "string", dump: "large", keys: []string{"a"}, limits: SnapshotLimits{MaxValueBytes: 2}},
		{name: "collection item bytes", typ: "list", dump: "large", keys: []string{"a"}, limits: SnapshotLimits{MaxValueBytes: 2}},
		{name: "aggregate bytes", typ: "string", dump: "data", keys: []string{"a", "b"}, limits: SnapshotLimits{MaxBytes: 12}},
		{name: "negative limit", typ: "string", dump: "v", keys: []string{"a"}, limits: SnapshotLimits{MaxItems: -1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := hookClient(t, testRedisHook{process: func(cmd redis.Cmder) error { return snapshotReply(cmd, tc.typ, tc.dump) }})
			if _, err := CaptureWithOptions(context.Background(), c, tc.keys, tc.limits); err == nil {
				t.Fatal("oversized snapshot accepted")
			}
		})
	}
}

func TestCaptureAbsoluteExpiry(t *testing.T) {
	const expiry int64 = 1800000000123
	c := hookClient(t, testRedisHook{process: func(cmd redis.Cmder) error {
		if err := snapshotReply(cmd, "string", "binary\x00\xff"); err != nil {
			return err
		}
		if cmd.Name() == "eval" {
			cmd.(*redis.Cmd).Val().([]interface{})[2] = "1800000000123"
		}
		if cmd.Name() == "pexpiretime" {
			setExpiryReply(cmd, expiry)
		}
		return nil
	}})
	snaps, err := Capture(context.Background(), c, []string{"k", "k"})
	if err != nil || len(snaps) != 1 {
		t.Fatalf("Capture=%v,%v", snaps, err)
	}
	if snaps[0].ExpiresAtMS != expiry || snaps[0].Fingerprint == "" {
		t.Fatalf("snapshot=%+v", snaps[0])
	}
}

func TestValidateRecoveryRequiresMatchingDBAndPostImage(t *testing.T) {
	f := executionFixture{typ: "string", dump: "old", postDump: "new", postExists: true, result: "OK"}
	out, err := Execute(context.Background(), f.client(t), "SET k new")
	if err != nil {
		t.Fatal(err)
	}
	var plan RecoveryPlan
	if err = json.Unmarshal([]byte(out.RecoveryPlan), &plan); err != nil {
		t.Fatal(err)
	}
	if plan.Kind != "redis" || plan.Mode != "manual_review" || plan.DB != 3 || !plan.RequiresManualApproval || len(plan.Post) != 1 {
		t.Fatalf("plan=%+v", plan)
	}
	for _, tc := range []struct {
		name, current string
		mutate        func(*RecoveryPlan)
		wantError     bool
	}{
		{name: "matches", current: "new"},
		{name: "unsupported recovery kind", current: "new", mutate: func(p *RecoveryPlan) { p.Kind = "automatic" }, wantError: true},
		{name: "missing recovery kind", current: "new", mutate: func(p *RecoveryPlan) { p.Kind = "" }, wantError: true},
		{name: "concurrent overwrite", current: "someone else", wantError: true},
		{name: "wrong database", current: "new", mutate: func(p *RecoveryPlan) { p.DB = 4 }, wantError: true},
		{name: "unknown write", current: "new", mutate: func(p *RecoveryPlan) { p.Post = nil }, wantError: true},
		{name: "tampered dump", current: "new", mutate: func(p *RecoveryPlan) { p.Pre[0].Dump = []byte("tampered") }, wantError: true},
		{name: "duplicate key", current: "new", mutate: func(p *RecoveryPlan) {
			p.Keys = append(p.Keys, p.Keys[0])
			p.Pre = append(p.Pre, p.Pre[0])
			p.Post = append(p.Post, p.Post[0])
		}, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var candidate RecoveryPlan
			if err := json.Unmarshal([]byte(out.RecoveryPlan), &candidate); err != nil {
				t.Fatal(err)
			}
			if tc.mutate != nil {
				tc.mutate(&candidate)
			}
			c := hookClient(t, testRedisHook{process: func(cmd redis.Cmder) error {
				if cmd.Name() == "restore" || cmd.Name() == "del" || cmd.Name() == "set" {
					t.Fatal("validation attempted write")
				}
				return snapshotReply(cmd, "string", tc.current)
			}})
			err := ValidateRecovery(context.Background(), c, encodePlan(candidate))
			if (err != nil) != tc.wantError {
				t.Fatalf("ValidateRecovery=%v", err)
			}
		})
	}
}

func TestCaptureRejectsItemLimitAndDumpFailure(t *testing.T) {
	for _, name := range []string{"item limit", "dump limit", "dump failure", "watch conflict"} {
		t.Run(name, func(t *testing.T) {
			h := testRedisHook{process: func(cmd redis.Cmder) error {
				if cmd.Name() == "eval" && name != "watch conflict" {
					if name == "dump failure" {
						return io.EOF
					}
					return errors.New("Lua snapshot " + name + " exceeded")
				}
				return snapshotReply(cmd, "list", "v")
			}}
			if name == "watch conflict" {
				h.pipeline = func([]redis.Cmder) error { return redis.TxFailedErr }
			}
			if snaps, err := Capture(context.Background(), hookClient(t, h), []string{"k"}); err == nil || snaps != nil {
				t.Fatalf("snapshot=%v err=%v", snaps, err)
			}
		})
	}
}

func TestPlanCommandsPersistentAndAbsent(t *testing.T) {
	s := Snapshot{Key: "persist", Type: "string", Exists: true, ExpiresAtMS: -1, Dump: []byte("data")}
	s.Fingerprint = fingerprint(true, s.Dump, -1)
	absent := Snapshot{Key: "absent", Type: "none", ExpiresAtMS: -2, Fingerprint: fingerprint(false, nil, -2)}
	plan := RecoveryPlan{Kind: "redis", Mode: "manual_review", DB: 3, Keys: []string{s.Key, absent.Key}, Pre: []Snapshot{s, absent}, RequiresManualApproval: true}
	got, err := PlanCommands(encodePlan(plan))
	want := [][]interface{}{{"RESTORE", "persist", int64(0), []byte("data"), "REPLACE"}, {"DEL", "absent"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("commands=%#v err=%v", got, err)
	}
}

func TestCaptureRejectsLimitsAboveRecoveryCapacity(t *testing.T) {
	for _, limits := range []SnapshotLimits{{MaxKeys: MaxSnapshotKeys + 1}, {MaxItems: MaxSnapshotItems + 1}, {MaxBytes: MaxSnapshotBytes + 1}, {MaxValueBytes: MaxSnapshotValueBytes + 1}} {
		c := hookClient(t, testRedisHook{process: func(cmd redis.Cmder) error { t.Fatalf("unexpected command %s", cmd.Name()); return nil }})
		if _, err := CaptureWithOptions(context.Background(), c, []string{"k"}, limits); err == nil {
			t.Fatalf("accepted limits %+v", limits)
		}
	}
}

func TestPlanCommandsRejectsZeroAbsoluteExpiry(t *testing.T) {
	s := Snapshot{Key: "k", Type: "string", Exists: true, Dump: []byte("old"), ExpiresAtMS: 0}
	s.Fingerprint = fingerprint(true, s.Dump, 0)
	plan := RecoveryPlan{Kind: "redis", Mode: "manual_review", DB: 3, Keys: []string{"k"}, Pre: []Snapshot{s}, RequiresManualApproval: true}
	if cmds, err := PlanCommands(encodePlan(plan)); err == nil {
		t.Fatalf("zero absolute expiry would become persistent: %v", cmds)
	}
}

func TestCaptureRejectsInvalidServerBudget(t *testing.T) {
	c := hookClient(t, testRedisHook{process: func(cmd redis.Cmder) error {
		if err := snapshotReply(cmd, "list", "item"); err != nil {
			return err
		}
		if cmd.Name() == "eval" {
			cmd.(*redis.Cmd).Val().([]interface{})[3] = int64(-1)
		}
		return nil
	}})
	if snaps, err := Capture(context.Background(), c, []string{"k"}); err == nil || snaps != nil {
		t.Fatalf("snaps=%v err=%v", snaps, err)
	}
}

func TestCapturePreservesLargeAbsoluteExpiry(t *testing.T) {
	const expiry int64 = 1 << 54
	c := hookClient(t, testRedisHook{process: func(cmd redis.Cmder) error {
		if err := snapshotReply(cmd, "string", "old"); err != nil {
			return err
		}
		if cmd.Name() == "eval" {
			cmd.(*redis.Cmd).Val().([]interface{})[2] = "18014398509481984"
		}
		if cmd.Name() == "pexpiretime" {
			setExpiryReply(cmd, expiry)
		}
		return nil
	}})
	snaps, err := Capture(context.Background(), c, []string{"k"})
	if err != nil || len(snaps) != 1 || snaps[0].ExpiresAtMS != expiry {
		t.Fatalf("snaps=%v err=%v", snaps, err)
	}
}

func TestRecoveryCandidateDiscriminators(t *testing.T) {
	f := executionFixture{typ: "string", dump: "old", postDump: "new", postExists: true, result: "OK"}
	out, err := Execute(context.Background(), f.client(t), "SET k new")
	if err != nil {
		t.Fatal(err)
	}
	var encoded map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out.RecoveryPlan), &encoded); err != nil {
		t.Fatal(err)
	}
	if string(encoded["kind"]) != `"redis"` || string(encoded["mode"]) != `"manual_review"` {
		t.Errorf("recovery discriminators: kind=%s mode=%s", encoded["kind"], encoded["mode"])
	}
	for _, tc := range []struct {
		name, kind, mode string
		valid            bool
	}{
		{name: "redis manual candidate", kind: "redis", mode: "manual_review", valid: true},
		{name: "legacy overloaded kind", kind: "manual_review", mode: "manual_review"},
		{name: "other engine", kind: "mongo", mode: "manual_review"},
		{name: "missing kind", mode: "manual_review"},
		{name: "missing mode", kind: "redis"},
		{name: "automatic mode", kind: "redis", mode: "automatic"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			candidate := make(map[string]json.RawMessage, len(encoded))
			for key, value := range encoded {
				candidate[key] = value
			}
			delete(candidate, "kind")
			delete(candidate, "mode")
			if tc.kind != "" {
				candidate["kind"], _ = json.Marshal(tc.kind)
			}
			if tc.mode != "" {
				candidate["mode"], _ = json.Marshal(tc.mode)
			}
			data, err := json.Marshal(candidate)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := PlanCommands(string(data)); (err == nil) != tc.valid {
				t.Errorf("PlanCommands valid=%t err=%v", tc.valid, err)
			}
			c := hookClient(t, testRedisHook{process: func(cmd redis.Cmder) error {
				return snapshotReply(cmd, "string", "new")
			}})
			if err := ValidateRecovery(context.Background(), c, string(data)); (err == nil) != tc.valid {
				t.Errorf("ValidateRecovery valid=%t err=%v", tc.valid, err)
			}
		})
	}
}

func TestCaptureUsesBudgetedServerReply(t *testing.T) {
	for _, typ := range []string{"string", "list", "set", "hash", "zset", "none"} {
		t.Run(typ, func(t *testing.T) {
			c := hookClient(t, testRedisHook{process: func(cmd redis.Cmder) error {
				switch cmd.Name() {
				case "watch", "unwatch", "multi", "exec", "ping", "pexpiretime":
					return snapshotReply(cmd, typ, "old")
				case "eval":
					args := cmd.Args()
					if len(args) != 8 || args[2] != 1 || args[3] != "k" || args[4] != int64(5) || args[5] != int64(64) || args[6] != int64(128) {
						t.Fatalf("missing server budgets: %v", args)
					}
					dump, expiry, bytes := "old", "-1", int64(7)
					if typ == "none" {
						dump, expiry, bytes = "", "-2", 1
					}
					cmd.(*redis.Cmd).SetVal([]interface{}{typ, dump, expiry, bytes})
					return nil
				default:
					t.Fatalf("unbounded client read: %s", cmd.Name())
					return nil
				}
			}})
			snaps, err := CaptureWithOptions(context.Background(), c, []string{"k"}, SnapshotLimits{MaxItems: 5, MaxValueBytes: 64, MaxBytes: 128})
			if err != nil || len(snaps) != 1 || snaps[0].Type != typ || snaps[0].Exists != (typ != "none") {
				t.Fatalf("snapshots=%v err=%v", snaps, err)
			}
		})
	}
}

func TestCaptureSharesTotalBudgetAcrossKeys(t *testing.T) {
	var budgets []int64
	c := hookClient(t, testRedisHook{process: func(cmd redis.Cmder) error {
		if cmd.Name() == "eval" {
			budgets = append(budgets, cmd.Args()[6].(int64))
		}
		return snapshotReply(cmd, "string", "old")
	}})
	snaps, err := CaptureWithOptions(context.Background(), c, []string{"a", "b"}, SnapshotLimits{MaxBytes: 14})
	if err != nil || len(snaps) != 2 || !reflect.DeepEqual(budgets, []int64{14, 7}) {
		t.Fatalf("snapshots=%v budgets=%v err=%v", snaps, budgets, err)
	}
}

func TestCaptureRejectsMismatchedExactExpiry(t *testing.T) {
	c := hookClient(t, testRedisHook{process: func(cmd redis.Cmder) error {
		if err := snapshotReply(cmd, "string", "old"); err != nil {
			return err
		}
		if cmd.Name() == "eval" {
			cmd.(*redis.Cmd).Val().([]interface{})[2] = "1800000000123"
		}
		return nil
	}})
	if snaps, err := Capture(context.Background(), c, []string{"k"}); err == nil || snaps != nil {
		t.Fatalf("accepted mismatched expiry: %v, %v", snaps, err)
	}
}

func TestCaptureRejectsMalformedBoundedReplyBeforeTransaction(t *testing.T) {
	for _, tc := range []struct {
		name  string
		reply interface{}
	}{
		{"not an array", "unexpected"},
		{"truncated", []interface{}{"string", "old", "-1"}},
		{"wrong type", []interface{}{int64(1), "old", "-1", int64(7)}},
		{"non-binary dump field", []interface{}{"string", int64(1), "-1", int64(7)}},
		{"numeric expiry loses precision", []interface{}{"string", "old", int64(-1), int64(7)}},
		{"numeric budget required", []interface{}{"string", "old", "-1", "7"}},
		{"underreported bytes", []interface{}{"string", "old", "-1", int64(3)}},
		{"reply exceeds total budget", []interface{}{"string", "old", "-1", int64(15)}},
		{"reply exceeds value budget", []interface{}{"string", "12345", "-1", int64(11)}},
		{"unknown type", []interface{}{"stream", "old", "-1", int64(7)}},
		{"empty existing dump", []interface{}{"string", "", "-1", int64(1)}},
		{"absent with dump", []interface{}{"none", "old", "-1", int64(7)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := hookClient(t, testRedisHook{process: func(cmd redis.Cmder) error {
				if cmd.Name() == "eval" {
					cmd.(*redis.Cmd).SetVal(tc.reply)
					return nil
				}
				return snapshotReply(cmd, "string", "old")
			}, pipeline: func([]redis.Cmder) error {
				t.Fatal("invalid pre-image must not submit EXEC")
				return nil
			}})
			snaps, err := CaptureWithOptions(context.Background(), c, []string{"k"}, SnapshotLimits{MaxBytes: 14, MaxValueBytes: 4})
			if err == nil || snaps != nil {
				t.Fatalf("snapshots=%v err=%v", snaps, err)
			}
		})
	}
}

func TestCaptureRemainingBudgetIsNotReset(t *testing.T) {
	var budgets []int64
	c := hookClient(t, testRedisHook{process: func(cmd redis.Cmder) error {
		if cmd.Name() == "eval" {
			budgets = append(budgets, cmd.Args()[6].(int64))
			if len(budgets) == 2 {
				return errors.New("ERR user_script: snapshot total byte limit exceeded")
			}
		}
		return snapshotReply(cmd, "string", "old")
	}, pipeline: func([]redis.Cmder) error {
		t.Fatal("exhausted total budget must not submit EXEC")
		return nil
	}})
	snaps, err := CaptureWithOptions(context.Background(), c, []string{"a", "b"}, SnapshotLimits{MaxBytes: 13})
	if err == nil || snaps != nil || !reflect.DeepEqual(budgets, []int64{13, 6}) {
		t.Fatalf("snapshots=%v budgets=%v err=%v", snaps, budgets, err)
	}
}

// TestParseRecoveryRejectsMissingRequiredFields 恢复候选不再有版本号，
// 改由必需字段（Kind/Mode/DB/Keys/Pre/RequiresManualApproval）把关。
func TestParseRecoveryRejectsMissingRequiredFields(t *testing.T) {
	s := Snapshot{Key: "k", Type: "string", Exists: true, ExpiresAtMS: -1, Dump: []byte("data")}
	s.Fingerprint = fingerprint(true, s.Dump, -1)
	base := RecoveryPlan{Kind: "redis", Mode: "manual_review", DB: 3, Keys: []string{"k"}, Pre: []Snapshot{s}, RequiresManualApproval: true}
	if _, err := parseRecovery(encodePlan(base)); err != nil {
		t.Fatalf("合法候选应被接受: %v", err)
	}
	for _, tc := range []struct {
		name   string
		mutate func(*RecoveryPlan)
	}{
		{"missing kind", func(p *RecoveryPlan) { p.Kind = "" }},
		{"missing mode", func(p *RecoveryPlan) { p.Mode = "" }},
		{"negative db", func(p *RecoveryPlan) { p.DB = -1 }},
		{"no keys", func(p *RecoveryPlan) { p.Keys = nil; p.Pre = nil }},
		{"keys length mismatch", func(p *RecoveryPlan) { p.Keys = append(p.Keys, "k2") }},
		{"manual approval required", func(p *RecoveryPlan) { p.RequiresManualApproval = false }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan := base
			plan.Keys = append([]string(nil), base.Keys...)
			plan.Pre = append([]Snapshot(nil), base.Pre...)
			tc.mutate(&plan)
			if _, err := parseRecovery(encodePlan(plan)); err == nil {
				t.Fatalf("缺必需字段的候选应被拒绝: %+v", plan)
			}
		})
	}
}

// TestParseRecoveryRejectsLegacyVersionedCandidate 旧版带 version 字段的候选
// 不再被接受：恢复候选是持久化 JSON，格式已统一，去掉版本号后旧候选直接失效。
func TestParseRecoveryRejectsLegacyVersionedCandidate(t *testing.T) {
	s := Snapshot{Key: "k", Type: "string", Exists: true, ExpiresAtMS: -1, Dump: []byte("data")}
	s.Fingerprint = fingerprint(true, s.Dump, -1)
	legacy := `{"version":1,"kind":"redis","mode":"manual_review","db":3,"keys":["k"],"pre":[{"key":"k","type":"string","exists":true,"dump":"ZGF0YQ==","expiry":-1,"fingerprint":"` + s.Fingerprint + `"}],"requires_manual_approval":true}`
	if _, err := parseRecovery(legacy); err == nil {
		t.Fatal("带 version 的旧候选应被拒绝")
	}
}
