package rediscmd

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"unicode/utf8"

	"github.com/redis/go-redis/v9"
)

const (
	MaxSnapshotKeys             = 1000
	MaxSnapshotItems            = 10000
	MaxSnapshotBytes            = 16 << 20
	MaxSnapshotValueBytes       = 1 << 20
	maxRecoveryPlanBytes        = 4 * MaxSnapshotBytes
	maxExactLuaInteger    int64 = 1<<53 - 1
)

// SnapshotLimits bounds raw value sizes and serialized bytes before Lua returns
// content to the client. Zero uses defaults; options may only tighten them.
// Redis must still allocate scan replies and DUMP internally; server memory is not bounded.
type SnapshotLimits struct {
	MaxKeys       int
	MaxItems      int64
	MaxBytes      int64
	MaxValueBytes int64
}

func (l SnapshotLimits) normalized() (SnapshotLimits, error) {
	if l.MaxKeys < 0 || l.MaxItems < 0 || l.MaxBytes < 0 || l.MaxValueBytes < 0 {
		return l, errors.New("snapshot limits must not be negative")
	}
	if l.MaxKeys == 0 {
		l.MaxKeys = MaxSnapshotKeys
	}
	if l.MaxItems == 0 {
		l.MaxItems = MaxSnapshotItems
	}
	if l.MaxBytes == 0 {
		l.MaxBytes = MaxSnapshotBytes
	}
	if l.MaxValueBytes == 0 {
		l.MaxValueBytes = MaxSnapshotValueBytes
	}
	if l.MaxKeys > MaxSnapshotKeys || l.MaxItems > MaxSnapshotItems || l.MaxBytes > MaxSnapshotBytes || l.MaxValueBytes > MaxSnapshotValueBytes {
		return l, errors.New("snapshot limits exceed recovery capacity")
	}
	return l, nil
}

// Snapshot uses Redis server absolute expiry (Redis 7+), never a reusable relative TTL.
// Dump is the binary RESTORE payload; JSON encodes it as base64.
type Snapshot struct {
	Key    string `json:"key"`
	Type   string `json:"type"`
	Exists bool   `json:"exists"`

	ExpiresAtMS int64  `json:"expiry"` // -2 absent, -1 persistent, otherwise Unix milliseconds
	Dump        []byte `json:"dump,omitempty"`
	Fingerprint string `json:"fingerprint"`
}

func fingerprint(exists bool, dump []byte, expiry int64) string {
	h := sha256.New()
	fmt.Fprintf(h, "%t:%d:", exists, expiry)
	_, _ = h.Write(dump)
	return hex.EncodeToString(h.Sum(nil))
}

func Capture(ctx context.Context, client redis.UniversalClient, keys []string) ([]Snapshot, error) {
	return CaptureWithOptions(ctx, client, keys, SnapshotLimits{})
}

// CaptureWithOptions validates the complete read with WATCH/EXEC. No retry on conflict.
func CaptureWithOptions(ctx context.Context, client redis.UniversalClient, keys []string, limits SnapshotLimits) ([]Snapshot, error) {
	limits, err := limits.normalized()
	if err != nil {
		return nil, err
	}
	if err = validateRecoveryKeys(keys); err != nil {
		return nil, err
	}
	keys = uniqueKeys(keys)
	if len(keys) == 0 {
		return nil, nil
	}
	if len(keys) > limits.MaxKeys {
		return nil, fmt.Errorf("snapshot key limit %d exceeded", limits.MaxKeys)
	}
	if _, err = clientDB(client, keys, false); err != nil {
		return nil, err
	}
	var snaps []Snapshot
	err = client.Watch(ctx, func(tx *redis.Tx) error {
		var e error
		snaps, e = capture(ctx, tx, keys, limits)
		if e != nil {
			return e
		}
		_, e = tx.TxPipelined(ctx, func(p redis.Pipeliner) error { p.Ping(ctx); return nil })
		return e
	}, keys...)
	if err != nil {
		return nil, err
	}
	return snaps, nil
}

// Recovery JSON uses string keys; reject invalid UTF-8 instead of silently changing targets.
func validateRecoveryKeys(keys []string) error {
	for _, key := range keys {
		if !utf8.ValidString(key) {
			return errors.New("non-UTF-8 keys are unsupported by recovery JSON")
		}
	}
	return nil
}

func uniqueKeys(keys []string) []string {
	seen := make(map[string]bool, len(keys))
	out := make([]string, 0, len(keys))
	for _, key := range keys {
		if !seen[key] {
			seen[key] = true
			out = append(out, key)
		}
	}
	return out
}

func capture(ctx context.Context, client *redis.Tx, keys []string, limits SnapshotLimits) ([]Snapshot, error) {
	if len(keys) > limits.MaxKeys {
		return nil, fmt.Errorf("snapshot key limit %d exceeded", limits.MaxKeys)
	}
	snaps := make([]Snapshot, 0, len(keys))
	remaining := limits.MaxBytes
	for _, key := range keys {
		if int64(len(key)) > remaining {
			return nil, errors.New("snapshot total byte limit exceeded")
		}
		// Preserve the full int64 wire value, including expiries beyond Lua's exact
		// integer range. WATCH detects any intervening change; Lua checks it again.
		expiry, err := client.Do(ctx, "PEXPIRETIME", key).Int64()
		if err != nil {
			return nil, fmt.Errorf("PEXPIRETIME %q (Redis 7+ required): %w", key, err)
		}
		cmd := client.Eval(ctx, captureScript, []string{key}, limits.MaxItems, limits.MaxValueBytes, remaining, strconv.FormatInt(expiry, 10))
		if err := cmd.Err(); err != nil {
			return nil, fmt.Errorf("bounded snapshot %q: %w", key, err)
		}
		fields, ok := cmd.Val().([]interface{})
		if !ok || len(fields) != 4 {
			return nil, errors.New("invalid bounded snapshot reply")
		}
		typ, ok1 := fields[0].(string)
		dump, ok2 := fields[1].(string)
		expiryText, ok3 := fields[2].(string)
		bytes, ok4 := fields[3].(int64)
		if !ok1 || !ok2 || !ok3 || !ok4 || expiryText != strconv.FormatInt(expiry, 10) || bytes < int64(len(key)+len(dump)) || bytes > remaining || int64(len(dump)) > limits.MaxValueBytes {
			return nil, errors.New("invalid bounded snapshot fields/budget")
		}
		exists := typ != "none"
		switch typ {
		case "none":
			if expiry != -2 || dump != "" {
				return nil, errors.New("invalid absent snapshot")
			}
		case "string", "list", "set", "hash", "zset":
			if expiry < -1 || expiry == 0 || dump == "" {
				return nil, errors.New("invalid snapshot expiry/existence")
			}
		default:
			return nil, errors.New("unsupported snapshot type")
		}
		snaps = append(snaps, Snapshot{Key: key, Type: typ, Exists: exists, ExpiresAtMS: expiry, Dump: []byte(dump), Fingerprint: fingerprint(exists, []byte(dump), expiry)})
		remaining -= bytes
	}
	return snaps, nil
}

// Lua checks type, cardinality, raw value sizes and the final serialized size
// before returning any content to the client. SCAN batches and DUMP still allocate
// on the Redis server; these budgets do not bound server memory or execution time.
// WATCH covers the exact wire expiry read preceding the pre-image EVAL.
const boundedSnapshotLua = `
local function snapshot(key, maxItems, maxValue, budget, exactExpiry)
 local typ = redis.call('TYPE', key).ok
 local pttl = redis.call('PTTL', key)
 local expiry = redis.call('PEXPIRETIME', key)
 if exactExpiry then
  if expiry ~= tonumber(exactExpiry) then error('snapshot expiry changed') end
 elseif expiry > 9007199254740991 then
  error('post-image expiry exceeds exact Lua integer range')
 end
 local total = string.len(key)
 if total > budget then error('snapshot total byte limit exceeded') end
 if typ == 'none' then
  if pttl ~= -2 or expiry ~= -2 then error('inconsistent absent snapshot') end
  return typ, '', exactExpiry or expiry, total
 end
 if pttl < -1 or expiry < -1 or expiry == 0 or ((pttl == -1) ~= (expiry == -1)) then
  error('invalid snapshot expiry')
 end
 local lengthCommand = {string='STRLEN', list='LLEN', set='SCARD', hash='HLEN', zset='ZCARD'}
 if not lengthCommand[typ] then error('unsupported snapshot type') end
 local count = redis.call(lengthCommand[typ], key)
 if count < 0 then error('invalid snapshot length') end
 if typ ~= 'string' and count > maxItems then error('snapshot item limit exceeded') end
 local function account(value)
  local size = string.len(value)
  if size > maxValue then error('snapshot value byte limit exceeded') end
  total = total + size
  if total > budget then error('snapshot total byte limit exceeded') end
 end
 if typ == 'string' then
  if count > maxValue then error('snapshot value byte limit exceeded') end
  total = total + count
  if total > budget then error('snapshot total byte limit exceeded') end
 elseif typ == 'list' then
  for i = 0, count - 1 do account(redis.call('LINDEX', key, i)) end
 else
  local scanCommand = {set='SSCAN', hash='HSCAN', zset='ZSCAN'}
  local fieldExpiry = typ == 'hash' and redis.call('COMMAND', 'INFO', 'HPEXPIRETIME')[1]
  local cursor, steps, seen = '0', 0, 0
  repeat
   local page = redis.call(scanCommand[typ], key, cursor, 'COUNT', 128)
   cursor = page[1]
   steps = steps + 1
   if steps > maxItems + 1 then error('snapshot scan budget exceeded') end
   for _, value in ipairs(page[2]) do account(value) end
   local width = typ == 'set' and 1 or 2
   if #page[2] % width ~= 0 then error('invalid snapshot scan reply') end
   if fieldExpiry then
    for i = 1, #page[2], 2 do
     local expires = redis.call('HPEXPIRETIME', key, 'FIELDS', 1, page[2][i])
     if #expires ~= 1 or expires[1] ~= -1 then error('hash field expiry is unsupported by recovery') end
    end
   end
   seen = seen + #page[2] / width
   if seen > maxItems then error('snapshot item limit exceeded') end
  until cursor == '0'
  if seen < count then error('incomplete snapshot scan') end
 end
 local dump = redis.call('DUMP', key)
 if not dump then error('snapshot disappeared') end
 if string.len(dump) > maxValue then error('snapshot serialized value byte limit exceeded') end
 total = total + string.len(dump)
 if total > budget then error('snapshot total byte limit exceeded') end
 return typ, dump, exactExpiry or expiry, total
end
`

const captureScript = boundedSnapshotLua + `
local typ, dump, expiry, bytes = snapshot(KEYS[1], tonumber(ARGV[1]), tonumber(ARGV[2]), tonumber(ARGV[3]), ARGV[4])
return {typ, dump, expiry, bytes}
`

// Runs after the write in the same EXEC. All keys share one reply budget.
// An error returns no DUMP payload, but does not undo the preceding write.
const postImageScript = boundedSnapshotLua + `
local result = {}
local remaining = tonumber(ARGV[3])
for _, key in ipairs(KEYS) do
 local typ, dump, expiry, bytes = snapshot(key, tonumber(ARGV[1]), tonumber(ARGV[2]), remaining, nil)
 remaining = remaining - bytes
 table.insert(result, {typ == 'none' and 0 or 1, dump, expiry})
end
return result
`

// RecoveryPlan identifies Redis manual_review candidates, not automatic replay instructions.
// DB binds the Redis logical database; the caller must bind the data source identity.
// Missing Post means EXEC/post-image acknowledgement was lost; it cannot be validated.
type RecoveryPlan struct {
	Kind                   string      `json:"kind"` // redis
	Mode                   string      `json:"mode"` // manual_review
	DB                     int         `json:"db"`
	Keys                   []string    `json:"keys"`
	Pre                    []Snapshot  `json:"pre"`
	Post                   []PostImage `json:"post"`
	RequiresManualApproval bool        `json:"requires_manual_approval"`
}

type PostImage struct {
	Key         string `json:"key"`
	Fingerprint string `json:"fingerprint"`
	ExpiresAtMS int64  `json:"expiry"`
}

func parseRecovery(encoded string) (RecoveryPlan, error) {
	var plan RecoveryPlan
	if len(encoded) > maxRecoveryPlanBytes {
		return plan, errors.New("recovery plan byte limit exceeded")
	}
	if err := json.Unmarshal([]byte(encoded), &plan); err != nil {
		return plan, err
	}
	// 旧格式候选带版本号：恢复候选已无版本概念，直接拒绝，
	// 免得跨格式的候选被当成本格式执行。字段名探测不用结构体，
	// 避免在契约里重新引入版本字段。
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(encoded), &raw); err != nil {
		return plan, err
	}
	if _, legacy := raw["version"]; legacy {
		return plan, errors.New("legacy versioned recovery candidate is no longer accepted")
	}
	if plan.Kind != "redis" || plan.Mode != "manual_review" || plan.DB < 0 || !plan.RequiresManualApproval || len(plan.Keys) == 0 || len(plan.Keys) > MaxSnapshotKeys || len(plan.Keys) != len(plan.Pre) {
		return plan, errors.New("invalid recovery candidate schema")
	}
	if err := validateRecoveryKeys(plan.Keys); err != nil {
		return plan, err
	}
	if len(uniqueKeys(plan.Keys)) != len(plan.Keys) {
		return plan, errors.New("duplicate recovery keys")
	}
	if len(plan.Post) != 0 && len(plan.Post) != len(plan.Keys) {
		return plan, errors.New("incomplete post-image")
	}
	var total int64
	for i, s := range plan.Pre {
		if s.Key != plan.Keys[i] || s.Fingerprint != fingerprint(s.Exists, s.Dump, s.ExpiresAtMS) {
			return plan, errors.New("invalid pre-image fingerprint/key")
		}
		if (!s.Exists && (s.Type != "none" || s.ExpiresAtMS != -2 || len(s.Dump) != 0)) || (s.Exists && (s.ExpiresAtMS < -1 || s.ExpiresAtMS == 0 || len(s.Dump) == 0)) {
			return plan, errors.New("invalid pre-image expiry/existence")
		}
		if int64(len(s.Dump)) > MaxSnapshotValueBytes {
			return plan, errors.New("recovery value byte limit exceeded")
		}
		total += int64(len(s.Key) + len(s.Dump))
		if total > MaxSnapshotBytes {
			return plan, errors.New("recovery total byte limit exceeded")
		}
		if len(plan.Post) > 0 {
			p := plan.Post[i]
			decoded, err := hex.DecodeString(p.Fingerprint)
			if p.Key != s.Key || (p.ExpiresAtMS < -2 || p.ExpiresAtMS == 0) || err != nil || len(decoded) != sha256.Size {
				return plan, errors.New("invalid post-image fingerprint/key/expiry")
			}
		}
	}
	return plan, nil
}

// PlanCommands returns binary-safe CANDIDATE commands for manual review only.
// It performs no I/O and does not authorize execution. An executor must WATCH all
// keys, revalidate post-fingerprints in that watch, then apply in the same EXEC.
// Never run these commands after a separate ValidateRecovery as a safe rollback:
// another writer can intervene after validation returns.
func PlanCommands(encoded string) ([][]interface{}, error) {
	plan, err := parseRecovery(encoded)
	if err != nil {
		return nil, err
	}
	commands := make([][]interface{}, 0, len(plan.Pre))
	for _, s := range plan.Pre {
		if !s.Exists {
			commands = append(commands, []interface{}{"DEL", s.Key})
			continue
		}
		ttl := s.ExpiresAtMS
		if ttl == -1 {
			ttl = 0
		}
		command := []interface{}{"RESTORE", s.Key, ttl, s.Dump, "REPLACE"}
		if s.ExpiresAtMS >= 0 {
			command = append(command, "ABSTTL")
		}
		commands = append(commands, command)
	}
	return commands, nil
}

// ValidateRecovery is read-only conflict inspection, not an atomic recovery API
// or approval. A successful return is valid only at its WATCH/EXEC boundary.
func ValidateRecovery(ctx context.Context, client redis.UniversalClient, encoded string) error {
	plan, err := parseRecovery(encoded)
	if err != nil {
		return err
	}
	if len(plan.Post) != len(plan.Keys) {
		return errors.New("atomic post-image unavailable; manual investigation required")
	}
	db, err := clientDB(client, plan.Keys, false)
	if err != nil {
		return err
	}
	if db != plan.DB {
		return errors.New("recovery database does not match client database")
	}
	snapshots, err := Capture(ctx, client, plan.Keys)
	if err != nil {
		return err
	}
	for i, s := range snapshots {
		if s.Fingerprint != plan.Post[i].Fingerprint || s.ExpiresAtMS != plan.Post[i].ExpiresAtMS {
			return fmt.Errorf("recovery conflict at key %q", s.Key)
		}
	}
	return nil
}
