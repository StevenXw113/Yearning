package redischeck

import (
	"reflect"
	"strings"
	"testing"

	"engine/api"
)

// allOn 打开全部开关，用于验证规则本身；阈值取一个宽松值。
// Key 规范类配置（前缀 / 保护键 / 敏感键 / DB 范围）留空，避免干扰其他用例。
func allOn() Config {
	return Config{Version: RulesVersion,
		CommandSyntax:           true,
		UnknownCommand:          true,
		KeyExtraction:           true,
		KeyPrefix:               "",
		MaxKeyLen:               256,
		ForbiddenKeyPattern:     "",
		SensitiveKeyAccess:      "",
		DbScope:                 "",
		ForbidConnectionControl: true,

		ForbidDangerous:     true,
		ForbidAdmin:         true,
		ForbidDebug:         true,
		ForbidMonitor:       true,
		ForbidAclChange:     true,
		ForbidModuleChange:  true,
		ForbidReplica:       true,
		ForbidClusterChange: true,
		ForbidPersistence:   true,
		ForbidMigration:     true,
		ForbidMove:          true,

		ForbidKeysCommand:  true,
		ForbidRandomKey:    true,
		ScanMatchRequired:  true,
		MaxScanCount:       1000,
		FullCollectionRead: true,
		MaxReadElements:    1000,
		MaxReadKeys:        100,
		ExpensiveRead:      true,

		MaxValueSize:       1 << 20,
		MaxCommandPayload:  8 << 20,
		MaxWriteKeys:       100,
		MaxWriteElements:   1000,
		NonIdempotentWrite: true,
		LargeOffsetWrite:   1 << 20,
		ForbidRename:       true,
		CopyOverwrite:      true,
		StoreOperation:     true,

		RequireTTL:         true,
		TtlLossOnOverwrite: false,
		ForbidPersist:      true,
		MinTTL:             1,
		MaxTTL:             0,
		ImmediateExpire:    true,

		DeleteKey:          true,
		MaxDeleteKeys:      100,
		ProtectedKeyDelete: "",
		LargeRangeDelete:   true,

		ForbidScript:           true,
		ForbidScriptManagement: true,
		ForbidWatch:            true,
		ForbidBlockingCommand:  true,
		ForbidSubscription:     true,
		StreamStateChange:      true,
	}
}

func TestRegisteredRules(t *testing.T) {
	all := All()
	if len(all) == 0 {
		t.Fatal("未注册任何 Redis 规则")
	}
	seen := map[string]bool{}
	for _, r := range all {
		if r.Name() == "" || r.Desc() == "" {
			t.Errorf("规则 %q 缺少 Name 或 Desc", r.Name())
		}
		if seen[r.Name()] {
			t.Errorf("规则重复: %s", r.Name())
		}
		seen[r.Name()] = true
		if len(r.Modes()) == 0 {
			t.Errorf("规则 %s 未声明适用模式", r.Name())
		}
		if !ValidLevel(r.DefaultLevel()) {
			t.Errorf("规则 %s 默认级别非法: %s", r.Name(), r.DefaultLevel())
		}
		// 安全类必须默认拦截（Register 也会 panic 校验，这里是双保险）
		if r.Category() == CategorySecurity && r.DefaultLevel() != LevelError {
			t.Errorf("安全类规则 %s 的默认级别应为 error", r.Name())
		}
		// 规则名必须是 Redis 前缀，才能被 ConfigFromAPI 的反射映射取到
		if !strings.HasPrefix(r.Name(), "Redis") {
			t.Errorf("规则 %s 的名称应以 Redis 开头（proto 字段前缀约定）", r.Name())
		}
		// 每条规则都要有对应的 Config 字段，否则开关永远读不到
		if !(Config{Version: RulesVersion}).Has(r.Name()) {
			t.Errorf("规则 %s 在 Config 里没有同名字段：开关会变成「勾了不生效」", r.Name())
		}
	}
	if len(all) < 50 {
		t.Errorf("规则数量 %d 偏少，是否漏了 init 注册？", len(all))
	}
}

func TestCheckWriteMode(t *testing.T) {
	cfg := allOn()

	allow := []string{
		"SET app:k v EX 60",
		"DEL app:k1 app:k2",
		"HSET app:h f v",
		"LPUSH app:l a b",
		"EXPIRE app:k 60",
		"SADD app:s a b",
	}
	for _, line := range allow {
		if _, findings, err := Check(line, cfg); err != nil {
			t.Errorf("Check(%q) 不该报错: %v", line, err)
		} else if Blocked(findings) != nil {
			t.Errorf("Check(%q) 不该被拦截: %+v", line, Blocked(findings))
		}
	}

	block := map[string]string{
		"FLUSHALL":                  "FLUSHALL",
		"FLUSHDB":                   "FLUSHDB",
		"SHUTDOWN NOSAVE":           "SHUTDOWN",
		"CONFIG SET maxmemory 0":    "CONFIG",
		"DEBUG SLEEP 1":             "DEBUG",
		`EVAL "return 1" 0`:         "EVAL",
		"REPLICAOF NO ONE":          "REPLICAOF",
		"KEYS *":                    "KEYS",
		"ACL SETUSER u on":          "ACL",
		"MODULE LOAD /x.so":         "MODULE",
		"CLUSTER SETSLOT 1 NODE x":  "CLUSTER",
		"SAVE":                      "SAVE",
		"MIGRATE h 6379 key 0 1000": "MIGRATE",
		"RESTORE k 0 payload":       "RESTORE",
		"AUTH secret":               "AUTH",
		"MONITOR":                   "MONITOR",
		"SUBSCRIBE ch":              "SUBSCRIBE",
		"BLPOP q 30":                "BLPOP",
		"WATCH k":                   "WATCH",
		"MOVE k 1":                  "MOVE",
		"RENAME a b":                "RENAME",
	}
	for line, want := range block {
		_, findings, err := Check(line, cfg)
		if err != nil {
			// 危险/管理命令被判为 KindDDL，不应落到「不是变更命令」
			t.Errorf("Check(%q) 不该报用法错误: %v", line, err)
			continue
		}
		hit := Blocked(findings)
		if hit == nil {
			t.Errorf("Check(%q) 应被拦截", line)
			continue
		}
		if !strings.Contains(hit.Message, want) {
			t.Errorf("Check(%q) 提示应含 %q, got %v", line, want, hit.Message)
		}
	}
}

// 只读子命令不该被管理类规则一刀切拦下
func TestReadOnlySubcommandsAllowed(t *testing.T) {
	cfg := allOn()
	cfg.Mode = ModeQuery
	for _, line := range []string{"MEMORY USAGE app:key", "OBJECT ENCODING app:key", "SLOWLOG GET 10", "LATENCY LATEST", "XINFO STREAM app:key"} {
		_, f, e := Check(line, cfg)
		if e != nil || Blocked(f) != nil {
			t.Errorf("supported read %q: %v %v", line, e, f)
		}
	}
}

func TestCommandSyntax(t *testing.T) {
	cfg := Config{Version: RulesVersion, CommandSyntax: true}
	bad := []string{
		"SET app:k",
		"SET app:k v NX XX",
		"SET app:k v EX 60 KEEPTTL",
		"HSET app:h f",
		"MSET app:k1 v1 app:k2",
		"EXPIRE app:k",
	}
	for _, line := range bad {
		_, findings, err := Check(line, cfg)
		if err != nil {
			t.Errorf("Check(%q) 不该报用法错误: %v", line, err)
			continue
		}
		if Blocked(findings) == nil {
			t.Errorf("Check(%q) 应被语法规则拦截", line)
		}
	}
	for _, line := range []string{"SET app:k v", "HSET app:h f v", "MSET app:k1 v1 app:k2 v2"} {
		if _, findings, _ := Check(line, cfg); Blocked(findings) != nil {
			t.Errorf("Check(%q) 语法合法，不该拦截", line)
		}
	}
}

func TestUnknownCommand(t *testing.T) {
	cfg := Config{Version: RulesVersion, UnknownCommand: true}
	for _, line := range []string{"JSON.SET app:k $ {}", "BF.ADD app:k v", "FT.SEARCH idx *"} {
		_, findings, _ := Check(line, cfg)
		if Blocked(findings) == nil {
			t.Errorf("Check(%q) 应被 RedisUnknownCommand 拦截", line)
		}
	}
	if _, findings, _ := Check("SET app:k v", cfg); Blocked(findings) != nil {
		t.Error("已登记的命令不该被拦截")
	}
}

func TestKeyExtraction(t *testing.T) {
	// 源键与目标键都要识别出来
	cases := map[string][]string{
		"RENAME a b":            {"a", "b"},
		"COPY a b":              {"a", "b"},
		"MSET k1 v1 k2 v2":      {"k1", "k2"},
		"GET app:k":             {"app:k"},
		"ZUNIONSTORE out 2 a b": {"out", "a", "b"},
		"BITOP AND dest a b":    {"dest", "a", "b"},
	}
	for line, want := range cases {
		cmd, err := Parse(line)
		if err != nil {
			t.Fatalf("Parse(%q): %v", line, err)
		}
		got := map[string]bool{}
		for _, k := range cmd.Keys {
			got[k] = true
		}
		for _, w := range want {
			if !got[w] {
				t.Errorf("Parse(%q) 未识别出键 %q, got %v", line, w, cmd.Keys)
			}
		}
		if !cmd.KeysKnown {
			t.Errorf("Parse(%q) 应能识别键", line)
		}
	}

	// 未登记语义的命令无法识别键
	cmd, err := Parse("JSON.SET app:k $ {}")
	if err != nil {
		t.Fatal(err)
	}
	if cmd.KeysKnown {
		t.Error("未登记命令的 KeysKnown 应为 false")
	}
}

func TestKeyPrefixChecksTargetKeys(t *testing.T) {
	cfg := Config{Version: RulesVersion, KeyPrefix: "app:", Mode: ModeWrite}
	_, findings, _ := Check("RENAME app:x other:y", cfg)
	hit := Blocked(findings)
	if hit == nil {
		t.Fatal("目标键不在前缀范围内应被拦截")
	}
	if !strings.Contains(hit.Message, "other:y") {
		t.Errorf("提示应指出目标键, got %s", hit.Message)
	}

	if _, findings, _ := Check("RENAME app:x app:y", cfg); Blocked(findings) != nil {
		t.Error("源键与目标键都在前缀内，不该拦截")
	}
}

func TestKeyPatternRules(t *testing.T) {
	cfg := Config{Version: RulesVersion,
		ForbiddenKeyPattern: "sys:*, lock:*",
		SensitiveKeyAccess:  "*token*, *secret*",
		Mode:                ModeWrite,
	}
	_, findings, _ := Check("DEL lock:order:1", cfg)
	if f := Blocked(findings); f == nil || f.Rule != "RedisForbiddenKeyPattern" {
		t.Errorf("受保护键应被拦截, got %+v", findings)
	}
	_, findings, _ = Check("SET app:token:1 v", cfg)
	if !hasFinding(findings, "RedisSensitiveKeyAccess", LevelWarn) {
		t.Errorf("敏感键应给出提示, got %+v", findings)
	}
}

func TestDbScope(t *testing.T) {
	cfg := Config{Version: RulesVersion, DbScope: "0-3", Mode: ModeWrite}
	if _, f, e := CheckInDB("SET k v", "db5", cfg); e == nil && Blocked(f) == nil {
		t.Fatal("out-of-scope actual DB must fail")
	}
	if _, f, e := CheckInDB("SET k v", "db2", cfg); e != nil || Blocked(f) != nil {
		t.Fatalf("in-scope DB: %v %v", e, f)
	}
}

func TestTtlRules(t *testing.T) {
	cfg := Config{Version: RulesVersion, MinTTL: 60, MaxTTL: 3600, ImmediateExpire: true, Mode: ModeWrite}

	_, findings, _ := Check("SET app:k v EX 30", cfg)
	if !hasFinding(findings, "RedisMinTtl", LevelWarn) {
		t.Errorf("TTL 过小应提示, got %+v", findings)
	}
	_, findings, _ = Check("SET app:k v EX 86400", cfg)
	if !hasFinding(findings, "RedisMaxTtl", LevelWarn) {
		t.Errorf("TTL 过大应提示, got %+v", findings)
	}
	_, findings, _ = Check("EXPIRE app:k 0", cfg)
	if !hasFinding(findings, "RedisImmediateExpire", LevelWarn) {
		t.Errorf("立即过期应提示, got %+v", findings)
	}
	// value 恰好叫 EX 时不能把 value 当选项
	if _, findings, _ = Check("SET app:k EX", cfg); hasFinding(findings, "RedisMaxTtl", LevelWarn) {
		t.Error("value 是 EX 时不该被当作过期选项")
	}
}

func TestWriteLimitRules(t *testing.T) {
	cfg := Config{Version: RulesVersion, MaxWriteKeys: 2, MaxDeleteKeys: 2, MaxWriteElements: 2, Mode: ModeWrite}

	_, findings, _ := Check("DEL a b c", cfg)
	if !hasFinding(findings, "RedisMaxDeleteKeys", LevelError) {
		t.Errorf("删除键数超限应拦截, got %+v", findings)
	}
	_, findings, _ = Check("MSET a 1 b 2 c 3", cfg)
	if !hasFinding(findings, "RedisMaxWriteKeys", LevelError) {
		t.Errorf("写入键数超限应拦截, got %+v", findings)
	}
	_, findings, _ = Check("HSET h f1 v1 f2 v2 f3 v3", cfg)
	if !hasFinding(findings, "RedisMaxWriteElements", LevelError) {
		t.Errorf("写入元素数超限应拦截, got %+v", findings)
	}
}

func TestConfigFromAPIFillsSwitches(t *testing.T) {
	role := &api.AuditRole{RedisRules: api.RedisRules{Version: 1,
		RedisForbidDangerous:     true,
		RedisMaxWriteKeys:        100,
		RedisKeyPrefix:           "app:",
		RedisRequireTtl:          true,
		RedisDbScope:             "0-7",
		RedisForbiddenKeyPattern: "sys:*",
		RuleLevels:               map[string]string{"RedisForbidDangerous": "warn"},
	}}
	cfg := ConfigFromAPI(role, ModeQuery)

	if !cfg.ForbidDangerous {
		t.Error("redis_forbid_dangerous 未映射到 ForbidDangerous")
	}
	if cfg.MaxWriteKeys != 100 {
		t.Errorf("redis_max_write_keys 未映射, got %d", cfg.MaxWriteKeys)
	}
	if cfg.KeyPrefix != "app:" {
		t.Errorf("redis_key_prefix 未映射, got %q", cfg.KeyPrefix)
	}
	if !cfg.RequireTTL {
		t.Error("redis_require_ttl 未映射到 RequireTTL")
	}
	if cfg.DbScope != "0-7" || cfg.ForbiddenKeyPattern != "sys:*" {
		t.Errorf("字符串类开关未映射, got %+v", cfg)
	}
	if cfg.Mode != ModeQuery {
		t.Errorf("Mode 未设置, got %q", cfg.Mode)
	}
	if cfg.ForbidAdmin {
		t.Error("未配置的开关不该为 true")
	}
	if l := cfg.Level(commandRule{name: "RedisForbidDangerous", level: LevelError}); l != LevelWarn {
		t.Errorf("RuleLevels 未生效, got %s", l)
	}
}

func TestLevelFromRuleLevels(t *testing.T) {
	cfg := Config{Version: RulesVersion, DeleteKey: true}
	_, f, e := Check("DEL k", cfg)
	if e != nil || Severity(f) != 2 {
		t.Fatalf("default warning: %v %v", e, f)
	}
	cfg.Levels = map[string]string{"RedisDeleteKey": "observe"}
	_, f, e = Check("DEL k", cfg)
	if e != nil || Severity(f) != 3 {
		t.Fatalf("configured observe: %v %v", e, f)
	}
	cfg.Levels = map[string]string{"RedisDeleteKey": "bogus"}
	_, f, e = Check("DEL k", cfg)
	if e != nil || Severity(f) != 2 {
		t.Fatalf("invalid level falls back: %v %v", e, f)
	}
	cfg = allOn()
	cfg.Levels = map[string]string{"RedisForbidDangerous": "warn"}
	_, f, e = Check("FLUSHALL", cfg)
	if e == nil && Blocked(f) == nil {
		t.Fatal("configured warning must not disable the execution safety floor")
	}
}

func TestSwitchesOffMeansNoConfigurableFinding(t *testing.T) {
	for _, line := range []string{"SET k v", "DEL k", "HSET h f v"} {
		if _, f, e := Check(line, Config{Version: RulesVersion}); e != nil || len(f) != 0 {
			t.Errorf("supported command with rules off %q: %v %v", line, e, f)
		}
	}
}

func TestCheckQueryMode(t *testing.T) {
	cfg := allOn()
	cfg.Mode = ModeQuery

	for _, line := range []string{"GET app:k", "SCAN 0 MATCH app:* COUNT 10", "HGETALL app:h"} {
		if _, _, err := Check(line, cfg); err != nil {
			t.Errorf("查询模式 Check(%q) 不该报错: %v", line, err)
		}
	}
	for _, line := range []string{"SET app:k v", "DEL app:k", "HSET app:h f v"} {
		_, _, err := Check(line, cfg)
		if err == nil {
			t.Errorf("查询模式 Check(%q) 应被拒", line)
			continue
		}
		if !strings.Contains(err.Error(), "只读命令") {
			t.Errorf("查询模式 Check(%q) 的文案应说明只能只读, got %v", line, err)
		}
	}
}

func TestCheckUsageErrors(t *testing.T) {
	cfg := allOn()
	if _, _, err := Check("   ", cfg); err == nil {
		t.Error("空命令应报错")
	}
	if _, _, err := Check(`SET "unclosed`, cfg); err == nil {
		t.Error("引号未闭合应报错")
	}
	_, _, err := Check("GET app:k", cfg)
	if err == nil || !strings.Contains(err.Error(), "不是变更命令") {
		t.Errorf("变更模式下只读命令应报「不是变更命令」, got %v", err)
	}
}

// 每个 AuditRole 里的 Redis 开关都必须能在 Config 里找到对应字段
func TestConfigCoversContractSwitches(t *testing.T) {
	st := reflect.TypeOf(api.RedisRules{Version: 1})
	found := 0
	for i := 0; i < st.NumField(); i++ {
		name := st.Field(i).Name
		if !strings.HasPrefix(name, "Redis") {
			continue
		}
		found++
		if !(Config{Version: RulesVersion}).Has(name) {
			t.Errorf("契约字段 %s 在 Config 里没有对应字段（会导致该开关永远不生效）", name)
		}
	}
	if found == 0 {
		t.Fatal("AuditRole 里没有任何 Redis 字段，契约包是否已同步？")
	}
}

// hasFinding 是否命中指定规则且级别一致
func hasFinding(findings []Finding, rule string, level Level) bool {
	for _, f := range findings {
		if f.Rule == rule && f.Level == level {
			return true
		}
	}
	return false
}
