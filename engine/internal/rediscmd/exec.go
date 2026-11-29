package rediscmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"engine/rediscommand"

	"github.com/redis/go-redis/v9"
)

type ExecutionState string

const (
	StateNotStarted ExecutionState = "not_started"
	StateSucceeded  ExecutionState = "succeeded"
	StatePartial    ExecutionState = "partial"
	StateUnknown    ExecutionState = "unknown"
)

// Outcome must be retained even when Execute returns an error. NotStarted confirms
// no changes; Succeeded confirms the command and post-image; Partial means a write
// succeeded but recovery information is incomplete, or some effects are confirmed
// despite a command error. Unknown means the submission's effects are unconfirmed.
// Affected counts keys with changed data/expiry, excluding access metadata, and
// is meaningful only when AffectedKnown is true. RecoveryPlan always needs manual
// approval and is never automatically applied.
type Outcome struct {
	State         ExecutionState
	Affected      int64
	AffectedKnown bool
	RecoveryPlan  string
	Warning       string
}

type ExecuteOptions struct{ Limits SnapshotLimits }

func Execute(ctx context.Context, client redis.UniversalClient, line string) (Outcome, error) {
	return ExecuteWithOptions(ctx, client, line, ExecuteOptions{})
}

// ExecuteWithOptions performs one WATCH/EXEC attempt, with no application retry.
// Pre-images are read under WATCH; the write and post-image run in the same EXEC.
// Redis transactions do not roll back runtime command errors.
func ExecuteWithOptions(ctx context.Context, client redis.UniversalClient, line string, opts ExecuteOptions) (Outcome, error) {
	out := Outcome{State: StateNotStarted, AffectedKnown: true}
	command, err := rediscommand.Parse(line)
	if err != nil {
		return out, err
	}
	if command.Kind == rediscommand.KindQuery {
		return out, errors.New("这是只读命令，不需要执行变更")
	}
	name, args := command.Name, command.Args
	keys := command.AffectedKeys
	watchKeys := uniqueKeys(append(append([]string(nil), command.SourceKeys...), keys...))
	var readOnlySources []string
	for _, source := range command.SourceKeys {
		if !slices.Contains(keys, source) {
			readOnlySources = append(readOnlySources, source)
		}
	}
	if err = validateRecoveryKeys(keys); err != nil {
		return out, err
	}
	if len(keys) == 0 {
		return out, errors.New("cannot safely determine affected keys")
	}
	limits, err := opts.Limits.normalized()
	if err != nil {
		return out, err
	}
	if len(keys) > limits.MaxKeys {
		return out, fmt.Errorf("snapshot key limit %d exceeded", limits.MaxKeys)
	}
	db, err := clientDB(client, watchKeys, true)
	if err != nil {
		return out, err
	}
	err = client.Watch(ctx, func(tx *redis.Tx) error {
		// COPY can create an unsupported destination from a read-only source.
		// Validate those sources under the same WATCH before submitting any write.
		if _, e := capture(ctx, tx, readOnlySources, limits); e != nil {
			return e
		}
		pre, e := capture(ctx, tx, keys, limits)
		if e != nil {
			return e
		}
		plan := RecoveryPlan{Version: 1, Kind: "redis", Mode: "manual_review", DB: db, Keys: keys, Pre: pre, RequiresManualApproval: true}
		// Persist the pre-image even when EXEC's acknowledgement is lost.
		out.RecoveryPlan, e = preparePlan(plan)
		if e != nil {
			return e
		}
		if e = ctx.Err(); e != nil {
			out.RecoveryPlan = ""
			return e
		}
		var write, post *redis.Cmd
		out.State = StateUnknown
		out.AffectedKnown = false
		_, execErr := tx.TxPipelined(ctx, func(p redis.Pipeliner) error {
			iface := make([]interface{}, len(args))
			for i, a := range args {
				iface[i] = a
			}
			write = p.Do(ctx, iface...)
			post = p.Eval(ctx, postImageScript, keys, limits.MaxItems, limits.MaxValueBytes, limits.MaxBytes)
			return nil
		})
		if errors.Is(execErr, redis.TxFailedErr) || redis.IsExecAbortError(execErr) {
			out.State = StateNotStarted
			out.AffectedKnown = true
			out.RecoveryPlan = ""
			return execErr
		}
		// A transport error after handing EXEC to the client cannot establish commit.
		if execErr != nil && !isRedisReply(execErr) {
			out.Warning = "EXEC acknowledgement unavailable; do not retry automatically. Recovery candidate requires manual approval."
			return execErr
		}
		writeErr := write.Err()
		if errors.Is(writeErr, redis.Nil) {
			writeErr = nil
		} // e.g. SET NX or a successful SET GET on an absent key
		if writeErr != nil && !isRedisReply(writeErr) {
			out.Warning = "write result unknown; recovery candidate requires manual approval"
			return writeErr
		}
		postImages, postErr := decodePost(post, keys)
		if postErr == nil {
			plan.Post = postImages
			out.AffectedKnown = true
			for i, s := range pre {
				if s.Fingerprint != postImages[i].Fingerprint {
					out.Affected++
				}
			}
		}
		out.RecoveryPlan = encodePlan(plan)
		out.Warning = "Recovery is a candidate requiring manual approval; no automatic rollback is performed."
		if writeErr != nil {
			if postErr != nil {
				out.State = StateUnknown
				out.Warning += " Neither the write nor its post-image is confirmed; do not retry automatically."
				return fmt.Errorf("write result and post-image unavailable (%v): %w", postErr, writeErr)
			}
			out.State = StatePartial
			if out.AffectedKnown && out.Affected == 0 {
				out.State = StateNotStarted
				out.RecoveryPlan = ""
				out.Warning = ""
			}
			return writeErr
		}
		out.State = StateSucceeded
		if postErr != nil {
			out.State = StatePartial
			out.Affected, out.AffectedKnown = replyAffected(name, args, write.Val(), write.Err(), len(keys))
			out.Warning += " Write succeeded but its atomic post-image is unavailable."
			return postErr
		}
		return nil
	}, watchKeys...)
	return out, err
}

func isRedisReply(err error) bool {
	var reply redis.Error
	return errors.As(err, &reply) || errors.Is(err, redis.Nil)
}

// Replies only establish key counts for commands whose reply is unambiguous.
func replyAffected(name string, args []string, result interface{}, writeErr error, keyCount int) (int64, bool) {
	switch name {
	case "DEL", "UNLINK":
		n, ok := result.(int64)
		return n, ok && n >= 0 && n <= int64(keyCount)
	case "SET":
		for _, arg := range args[3:] {
			if strings.EqualFold(arg, "GET") {
				return 0, false
			}
		}
		if errors.Is(writeErr, redis.Nil) {
			return 0, true
		}
	}
	return 0, false
}

func encodePlan(plan RecoveryPlan) string {
	b, _ := json.Marshal(plan) // only concrete strings, integers and bytes
	return string(b)
}

// Reserve room for every possible post-image before submitting the write. JSON
// escaping of keys can grow much more than the raw snapshot byte count.
func preparePlan(plan RecoveryPlan) (string, error) {
	encoded := encodePlan(plan)
	size := len(encoded) - len("null") + 2 // replace null post with an array
	for i, key := range plan.Keys {
		row, _ := json.Marshal(PostImage{Key: key, Fingerprint: strings.Repeat("0", 64), ExpiresAtMS: 1<<63 - 1})
		size += len(row)
		if i > 0 {
			size++
		}
	}
	if size > maxRecoveryPlanBytes {
		return "", errors.New("recovery plan byte limit exceeded")
	}
	return encoded, nil
}

func decodePost(cmd *redis.Cmd, keys []string) ([]PostImage, error) {
	if err := cmd.Err(); err != nil {
		return nil, err
	}
	rows, ok := cmd.Val().([]interface{})
	if !ok || len(rows) != len(keys) {
		return nil, errors.New("invalid atomic post-image")
	}
	post := make([]PostImage, len(rows))
	for i, row := range rows {
		fields, ok := row.([]interface{})
		if !ok || len(fields) != 3 {
			return nil, errors.New("invalid atomic post-image row")
		}
		exists, ok1 := fields[0].(int64)
		dump, ok2 := fields[1].(string)
		expiry, ok3 := fields[2].(int64)
		if !ok1 || !ok2 || !ok3 || (exists != 0 && exists != 1) || (exists == 0 && (dump != "" || expiry != -2)) || (exists == 1 && (expiry < -1 || expiry == 0 || expiry > maxExactLuaInteger || dump == "")) {
			return nil, errors.New("invalid atomic post-image fields")
		}
		post[i] = PostImage{Key: keys[i], Fingerprint: fingerprint(exists == 1, []byte(dump), expiry), ExpiresAtMS: expiry}
	}
	return post, nil
}

// ExecuteQuery 执行一条只读命令，返回原始结果（供查询页使用）。
// 走同一套硬保底校验：查询页出现写命令在这里就被挡住。
func ExecuteQuery(ctx context.Context, client redis.UniversalClient, line string) (interface{}, error) {
	command, err := rediscommand.Parse(line)
	if err != nil {
		return nil, err
	}
	if command.Kind != rediscommand.KindQuery {
		return nil, errors.New("查询页只能执行只读命令，变更请到工单申请页提交")
	}
	iface := make([]interface{}, 0, len(command.Args))
	for _, a := range command.Args {
		iface = append(iface, a)
	}
	return client.Do(ctx, iface...).Result()
}

// clientDB rejects retrying clients before any write. Options are checked after
// go-redis initialization: standalone MaxRetries:-1 is normalized to zero.
func clientDB(client redis.UniversalClient, keys []string, writing bool) (int, error) {
	switch c := client.(type) {
	case *redis.Client:
		if c == nil {
			return 0, errors.New("nil Redis client")
		}
		if writing && c.Options().MaxRetries != 0 {
			return 0, errors.New("Redis writes require MaxRetries:-1 on client construction")
		}
		return c.Options().DB, nil
	case *redis.ClusterClient:
		if c == nil {
			return 0, errors.New("nil Redis cluster client")
		}
		for _, key := range keys[1:] {
			if redisSlot(key) != redisSlot(keys[0]) {
				return 0, errors.New("multi-key cross-slot safety is unsupported")
			}
		}
		if writing && (c.Options().MaxRetries > 0 || c.Options().MaxRedirects != 0) {
			return 0, errors.New("Redis cluster writes require MaxRetries:-1 and MaxRedirects:-1 on client construction")
		}
		return 0, nil
	default:
		return 0, errors.New("unsupported Redis client; retry and database policy cannot be verified")
	}
}

func redisSlot(key string) uint16 {
	if start := strings.IndexByte(key, '{'); start >= 0 {
		if end := strings.IndexByte(key[start+1:], '}'); end > 0 {
			key = key[start+1 : start+1+end]
		}
	}
	var crc uint16
	for i := 0; i < len(key); i++ {
		crc ^= uint16(key[i]) << 8
		for bit := 0; bit < 8; bit++ {
			if crc&0x8000 != 0 {
				crc = (crc << 1) ^ 0x1021
			} else {
				crc <<= 1
			}
		}
	}
	return crc % 16384
}
