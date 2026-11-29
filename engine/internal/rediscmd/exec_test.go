package rediscmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/redis/go-redis/v9"
	"io"
	"net"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestExecuteRejectsBeforeWriting(t *testing.T) {
	out, err := Execute(context.Background(), nil, "FLUSHALL")
	if err == nil || out.State != StateNotStarted || !out.AffectedKnown || out.Affected != 0 {
		t.Fatalf("preflight = %+v, %v; want known zero/not_started", out, err)
	}
}

type testRedisHook struct {
	process  func(redis.Cmder) error
	pipeline func([]redis.Cmder) error
}

func (h testRedisHook) DialHook(next redis.DialHook) redis.DialHook { return next }
func (h testRedisHook) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(_ context.Context, cmd redis.Cmder) error { return h.process(cmd) }
}
func (h testRedisHook) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return func(_ context.Context, cmds []redis.Cmder) error {
		if h.pipeline != nil {
			return h.pipeline(cmds)
		}
		for _, cmd := range cmds {
			if err := h.process(cmd); err != nil {
				return err
			}
		}
		return nil
	}
}
func hookClient(t *testing.T, h testRedisHook) *redis.Client {
	t.Helper()
	c := redis.NewClient(&redis.Options{MaxRetries: -1, DB: 3, Dialer: func(context.Context, string, string) (net.Conn, error) {
		t.Error("unexpected real connection")
		return nil, errors.New("network disabled")
	}})
	c.AddHook(h)
	t.Cleanup(func() { _ = c.Close() })
	return c
}
func snapshotReply(cmd redis.Cmder, typ string, dump string) error {
	switch cmd.Name() {
	case "exec":
		cmd.(*redis.SliceCmd).SetVal([]interface{}{})
	case "watch", "unwatch", "multi":
		cmd.(*redis.StatusCmd).SetVal("OK")
	case "ping":
		cmd.(*redis.StatusCmd).SetVal("PONG")
	case "pexpiretime":
		expiry := int64(-1)
		if typ == "none" {
			expiry = -2
		}
		cmd.(*redis.Cmd).SetVal(expiry)
	case "eval":
		args := cmd.Args()
		if len(args) != 8 {
			return fmt.Errorf("unexpected pre-image args %v", args)
		}
		maxItems, maxValue, budget := args[4].(int64), args[5].(int64), args[6].(int64)
		switch typ {
		case "none", "string", "list", "set", "hash", "zset":
		default:
			return errors.New("unsupported snapshot type")
		}
		expiry := args[7].(string)
		if typ == "none" {
			dump = ""
		}
		bytes := int64(len(args[3].(string)) + 2*len(dump))
		if maxItems < 1 || int64(len(dump)) > maxValue || bytes > budget {
			return errors.New("snapshot budget exceeded")
		}
		cmd.(*redis.Cmd).SetVal([]interface{}{typ, dump, expiry, bytes})
	default:
		return fmt.Errorf("unexpected command %s", cmd.Name())
	}
	return nil
}
func TestCaptureFailsClosedOnMetadataError(t *testing.T) {
	for _, tc := range []struct{ typ, failed string }{
		{"string", "pttl"}, {"string", "strlen"}, {"string", "pexpiretime"},
		{"list", "llen"}, {"set", "scard"}, {"hash", "hlen"}, {"zset", "zcard"},
	} {
		t.Run(tc.failed, func(t *testing.T) {
			failure := errors.New("metadata unavailable")
			c := hookClient(t, testRedisHook{process: func(cmd redis.Cmder) error {
				if cmd.Name() == "eval" {
					return fmt.Errorf("Lua %s failed: %w", tc.failed, failure)
				}
				return snapshotReply(cmd, tc.typ, "v")
			}})
			if _, err := Capture(context.Background(), c, []string{"k"}); !errors.Is(err, failure) {
				t.Fatalf("Capture error = %v, want metadata failure", err)
			}
		})
	}
}

type executionFixture struct {
	watched      []string
	reads        []string
	typ          string
	dump         string
	result       interface{}
	writeErr     error
	execErr      error
	postErr      error
	postDump     string
	postExists   bool
	writes       int
	transactions int
}

func (f *executionFixture) client(t *testing.T) *redis.Client {
	return hookClient(t, testRedisHook{
		process: func(cmd redis.Cmder) error {
			if cmd.Name() == "watch" {
				for _, key := range cmd.Args()[1:] {
					f.watched = append(f.watched, key.(string))
				}
			}
			if cmd.Name() == "eval" {
				f.reads = append(f.reads, cmd.Args()[3].(string))
			}
			return snapshotReply(cmd, f.typ, f.dump)
		},
		pipeline: func(cmds []redis.Cmder) error {
			f.transactions++
			if cmds[0].Name() != "multi" || cmds[len(cmds)-1].Name() != "exec" {
				t.Fatalf("write outside MULTI/EXEC: %v", cmds)
			}
			if f.execErr != nil {
				for _, cmd := range cmds {
					cmd.SetErr(f.execErr)
				}
				return f.execErr
			}
			for _, cmd := range cmds[1 : len(cmds)-1] {
				if cmd.Name() == "eval" {
					cmd.SetErr(f.postErr)
					if f.postErr == nil {
						exists, expiry := int64(0), int64(-2)
						if f.postExists {
							exists, expiry = 1, -1
						}
						cmd.(*redis.Cmd).SetVal([]interface{}{[]interface{}{exists, f.postDump, expiry}})
					}
				} else if cmd.Name() == "ping" {
					cmd.(*redis.StatusCmd).SetVal("PONG")
				} else {
					f.writes++
					cmd.(*redis.Cmd).SetVal(f.result)
					cmd.SetErr(f.writeErr)
				}
			}
			if f.writeErr != nil {
				return f.writeErr
			}
			return f.postErr
		},
	})
}
func TestExecuteConditionalSetNoChange(t *testing.T) {
	f := executionFixture{typ: "string", dump: "old", writeErr: redis.Nil, postDump: "old", postExists: true}
	out, err := Execute(context.Background(), f.client(t), "SET k new NX")
	if err != nil || out.State != StateSucceeded || !out.AffectedKnown || out.Affected != 0 || f.writes != 1 || out.RecoveryPlan == "" {
		t.Fatalf("no-op SET = %+v, %v; writes=%d", out, err, f.writes)
	}
}

func TestExecuteCommitOutcomes(t *testing.T) {
	for _, tc := range []struct {
		name, line, typ, pre, post string
		exists                     bool
		result                     interface{}
		writeErr, execErr, postErr error
		state                      ExecutionState
		known                      bool
		affected                   int64
	}{
		{name: "SET same snapshot", line: "SET k old", typ: "string", pre: "old", post: "old", exists: true, result: "OK", state: StateSucceeded, known: true},
		{name: "SET XX absent", line: "SET k value XX", typ: "none", writeErr: redis.Nil, state: StateSucceeded, known: true},
		{name: "no confirmed transaction results", line: "SET k value", typ: "string", pre: "old", writeErr: replyError("NOPERM MULTI denied"), postErr: replyError("NOPERM MULTI denied"), state: StateUnknown},
		{name: "delete absent", line: "DEL k", typ: "none", result: int64(0), state: StateSucceeded, known: true},
		{name: "set member unchanged", line: "SADD k old", typ: "set", pre: "old", post: "old", exists: true, result: int64(0), state: StateSucceeded, known: true},
		{name: "sorted set score changed with zero reply", line: "ZADD k 2 old", typ: "zset", pre: "old", post: "new", exists: true, result: int64(0), state: StateSucceeded, known: true, affected: 1},
		{name: "conditional SET GET nil succeeds", line: "SET k new GET", typ: "none", post: "new", exists: true, writeErr: redis.Nil, state: StateSucceeded, known: true, affected: 1},
		{name: "watch conflict", line: "SET k new", typ: "string", pre: "old", execErr: redis.TxFailedErr, state: StateNotStarted, known: true},
		{name: "queue rejected", line: "SET k new", typ: "string", pre: "old", execErr: replyError("EXECABORT transaction discarded"), state: StateNotStarted, known: true},
		{name: "lost exec reply", line: "SET k new", typ: "string", pre: "old", execErr: io.EOF, state: StateUnknown},
		{name: "deadline at exec", line: "SET k new", typ: "string", pre: "old", execErr: context.DeadlineExceeded, state: StateUnknown},
		{name: "post failure", line: "SET k new", typ: "string", pre: "old", result: "OK", postErr: replyError("ERR post-image limit"), state: StatePartial},
		{name: "post failure ambiguous count", line: "ZADD k 2 old", typ: "zset", pre: "old", result: int64(0), postErr: replyError("ERR post-image limit"), state: StatePartial},
		{name: "runtime partial mutation", line: "SET k new", typ: "string", pre: "old", post: "new", exists: true, writeErr: replyError("ERR runtime error"), state: StatePartial, known: true, affected: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := executionFixture{typ: tc.typ, dump: tc.pre, postDump: tc.post, postExists: tc.exists, result: tc.result, writeErr: tc.writeErr, execErr: tc.execErr, postErr: tc.postErr}
			c := f.client(t)
			// An absent key has both Redis expiry sentinels equal to -2.

			out, err := Execute(context.Background(), c, tc.line)
			if out.State != tc.state || out.AffectedKnown != tc.known || out.Affected != tc.affected || f.transactions != 1 {
				t.Fatalf("outcome=%+v err=%v transactions=%d", out, err, f.transactions)
			}
			if tc.state == StateSucceeded && err != nil {
				t.Fatal(err)
			}
			if tc.state != StateSucceeded && err == nil {
				t.Fatal("missing failure")
			}
			if tc.state == StateUnknown && (out.RecoveryPlan == "" || out.Warning == "") {
				t.Fatal("unknown write lost recovery candidate/warning")
			}
			if tc.state == StateNotStarted && (out.RecoveryPlan != "" || f.writes != 0) {
				t.Fatal("aborted transaction must not write or publish recovery")
			}
		})
	}
}

type replyError string

func (e replyError) Error() string { return string(e) }
func (e replyError) RedisError()   {}

func TestExecuteRejectsRetryAndUnsafeKeyPoliciesBeforeIO(t *testing.T) {
	for _, line := range []string{"COPY", "MOVE k 2", "COPY src dst DB 4", "BLPOP a b 1", "XADD k * f v"} {
		t.Run(line, func(t *testing.T) {
			c := hookClient(t, testRedisHook{process: func(cmd redis.Cmder) error { t.Fatalf("preflight issued %s", cmd.Name()); return nil }})
			out, err := Execute(context.Background(), c, line)
			if err == nil || out.State != StateNotStarted || !out.AffectedKnown || out.Affected != 0 {
				t.Fatalf("outcome=%+v err=%v", out, err)
			}
		})
	}
	c := redis.NewClient(&redis.Options{}) // defaults include automatic retries
	defer c.Close()
	out, err := Execute(context.Background(), c, "SET k v")
	if err == nil || out.State != StateNotStarted || !strings.Contains(err.Error(), "MaxRetries") {
		t.Fatalf("retry policy: %+v %v", out, err)
	}
	cluster := redis.NewClusterClient(&redis.ClusterOptions{Addrs: []string{"unused:6379"}, MaxRedirects: -1, MaxRetries: -1})
	defer cluster.Close()
	out, err = Execute(context.Background(), cluster, "DEL a b")
	if err == nil || out.State != StateNotStarted || !strings.Contains(err.Error(), "cross-slot") {
		t.Fatalf("cross-slot: %+v %v", out, err)
	}
	if redisSlot("{same}:a") != redisSlot("{same}:b") || redisSlot("123456789") != 12739 {
		t.Fatal("Redis slot calculation disagrees with known CRC16 vector")
	}
}

func TestExecuteUsesSharedKeySemantics(t *testing.T) {
	for _, line := range []string{`SET "" ""`, `SET k ""`, "COPY source destination"} {
		t.Run(line, func(t *testing.T) {
			f := executionFixture{typ: "string", dump: "old", postDump: "new", postExists: true, result: "OK"}
			out, err := Execute(context.Background(), f.client(t), line)
			if err != nil || out.State != StateSucceeded || !out.AffectedKnown || out.Affected != 1 {
				t.Fatalf("out=%+v err=%v", out, err)
			}
			var plan RecoveryPlan
			if err := json.Unmarshal([]byte(out.RecoveryPlan), &plan); err != nil {
				t.Fatal(err)
			}
			if len(plan.Keys) != 1 {
				t.Fatalf("snapshot contains read-only sources: %v", plan.Keys)
			}
			if line == "COPY source destination" {
				if plan.Keys[0] != "destination" || !reflect.DeepEqual(f.watched, []string{"source", "destination"}) || !reflect.DeepEqual(f.reads, []string{"source", "destination"}) {
					t.Fatalf("plan=%v watched=%v reads=%v", plan.Keys, f.watched, f.reads)
				}
			}
		})
	}
}

func TestExecuteClusterChecksSourceSlots(t *testing.T) {
	c := redis.NewClusterClient(&redis.ClusterOptions{Addrs: []string{"unused:6379"}, MaxRetries: -1, MaxRedirects: -1})
	defer c.Close()
	for _, line := range []string{"COPY source destination", "BITOP AND destination source", "PFMERGE destination source"} {
		out, err := Execute(context.Background(), c, line)
		if err == nil || !strings.Contains(err.Error(), "cross-slot") || out.State != StateNotStarted {
			t.Fatalf("line=%q out=%+v err=%v", line, out, err)
		}
	}
}

func TestExecuteRejectsNonUTF8RecoveryKeyBeforeIO(t *testing.T) {
	c := hookClient(t, testRedisHook{process: func(cmd redis.Cmder) error { t.Fatalf("unexpected command %s", cmd.Name()); return nil }})
	out, err := Execute(context.Background(), c, "SET "+string([]byte{255})+" value")
	if err == nil || out.State != StateNotStarted {
		t.Fatalf("out=%+v err=%v", out, err)
	}
}

func TestExecuteSnapshotFailureDoesNotSubmit(t *testing.T) {
	c := hookClient(t, testRedisHook{process: func(cmd redis.Cmder) error {
		if cmd.Name() == "eval" {
			return io.EOF
		}
		return snapshotReply(cmd, "string", "old")
	}, pipeline: func([]redis.Cmder) error { t.Fatal("pre-image failure must not submit EXEC"); return nil }})
	out, err := Execute(context.Background(), c, "SET k new")
	if err == nil || out.State != StateNotStarted || !out.AffectedKnown || out.Affected != 0 || out.RecoveryPlan != "" {
		t.Fatalf("out=%+v err=%v", out, err)
	}
}

func TestExecuteRejectsUnsupportedCopySourceBeforeWriting(t *testing.T) {
	for _, destinationType := range []string{"none", "string"} {
		t.Run(destinationType, func(t *testing.T) {
			writes := 0
			c := hookClient(t, testRedisHook{
				process: func(cmd redis.Cmder) error {
					if cmd.Name() == "pexpiretime" && cmd.Args()[1] == "source" || cmd.Name() == "eval" && cmd.Args()[3] == "source" {
						return snapshotReply(cmd, "stream", "stream-dump")
					}
					return snapshotReply(cmd, destinationType, "original")
				},
				pipeline: func(cmds []redis.Cmder) error {
					writes++
					return replyError("ERR unsupported snapshot type in post-image")
				},
			})
			out, err := Execute(context.Background(), c, "COPY source destination REPLACE")
			if err == nil || !strings.Contains(err.Error(), "unsupported snapshot type") || out.State != StateNotStarted || !out.AffectedKnown || out.Affected != 0 || out.RecoveryPlan != "" || writes != 0 {
				t.Fatalf("unsupported COPY source: outcome=%+v err=%v submissions=%d", out, err, writes)
			}
		})
	}
}

// The fixture models wire integers, including the driver's duration conversion.
func setExpiryReply(cmd redis.Cmder, value int64) {
	switch c := cmd.(type) {
	case *redis.Cmd:
		c.SetVal(value)
	case *redis.DurationCmd:
		if value < 0 {
			c.SetVal(time.Duration(value))
		} else {
			c.SetVal(time.Duration(value) * time.Millisecond)
		}
	default:
		panic("unexpected expiry command type")
	}
}

func TestExecuteRejectsInexactPostExpiry(t *testing.T) {
	c := hookClient(t, testRedisHook{process: func(cmd redis.Cmder) error { return snapshotReply(cmd, "string", "old") }, pipeline: func(cmds []redis.Cmder) error {
		for _, cmd := range cmds {
			if cmd.Name() == "set" {
				cmd.(*redis.Cmd).SetVal("OK")
			}
			if cmd.Name() == "eval" {
				cmd.(*redis.Cmd).SetVal([]interface{}{[]interface{}{int64(1), "new", int64(1 << 54)}})
			}
		}
		return nil
	}})
	out, err := Execute(context.Background(), c, "SET k new")
	if err == nil || out.State != StatePartial || out.AffectedKnown {
		t.Fatalf("out=%+v err=%v", out, err)
	}
}

func TestExecuteRejectsOversizedRecoveryJSONBeforeWriting(t *testing.T) {
	c := hookClient(t, testRedisHook{process: func(cmd redis.Cmder) error { return snapshotReply(cmd, "none", "") }, pipeline: func([]redis.Cmder) error { t.Fatal("unreviewable recovery JSON must fail before EXEC"); return nil }})
	out, err := Execute(context.Background(), c, "DEL "+strings.Repeat("<", 4<<20))
	if err == nil || out.State != StateNotStarted || !out.AffectedKnown || out.RecoveryPlan != "" {
		t.Fatalf("state=%s known=%v err=%v", out.State, out.AffectedKnown, err)
	}
}

func TestExecutePassesTightenedPostImageBudgets(t *testing.T) {
	c := hookClient(t, testRedisHook{process: func(cmd redis.Cmder) error { return snapshotReply(cmd, "string", "old") }, pipeline: func(cmds []redis.Cmder) error {
		for _, cmd := range cmds {
			if cmd.Name() == "eval" {
				args := cmd.Args()
				if len(args) != 7 || args[4] != int64(2) || args[5] != int64(8) || args[6] != int64(20) {
					t.Fatalf("post-image budgets: %v", args[2:])
				}
				cmd.(*redis.Cmd).SetVal([]interface{}{[]interface{}{int64(1), "new", int64(-1)}})
			} else if cmd.Name() == "set" {
				cmd.(*redis.Cmd).SetVal("OK")
			}
		}
		return nil
	}})
	out, err := ExecuteWithOptions(context.Background(), c, "SET k new", ExecuteOptions{Limits: SnapshotLimits{MaxItems: 2, MaxValueBytes: 8, MaxBytes: 20}})
	if err != nil || out.State != StateSucceeded || !out.AffectedKnown || out.Affected != 1 {
		t.Fatalf("outcome=%+v err=%v", out, err)
	}
}
