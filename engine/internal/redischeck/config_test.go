package redischeck

import (
	"encoding/json"
	"engine/api"
	"testing"
)

func TestConfigFromAPIRedisNamespace(t *testing.T) {
	var role api.AuditRole
	if err := json.Unmarshal([]byte(`{"rule_levels":{"RedisForbidDangerous":"error"},"redis":{"version":1,"redis_forbid_dangerous":true,"redis_max_write_keys":12,"redis_require_ttl":true,"redis_key_prefix":"app:","rule_levels":{"RedisForbidDangerous":"observe"}}}`), &role); err != nil {
		t.Fatal(err)
	}
	cfg := ConfigFromAPI(&role, ModeQuery)
	if !cfg.ForbidDangerous || cfg.MaxWriteKeys != 12 || !cfg.RequireTTL || cfg.KeyPrefix != "app:" || cfg.Mode != ModeQuery {
		t.Fatalf("nested Redis rules not applied: %+v", cfg)
	}
	if got := cfg.Level(commandRule{name: "RedisForbidDangerous", level: LevelError}); got != LevelObserve {
		t.Fatalf("Redis namespace level = %s, want observe", got)
	}
	if empty := ConfigFromAPI(nil, ModeWrite); empty.ForbidDangerous || empty.Mode != ModeWrite {
		t.Fatalf("nil rules changed: %+v", empty)
	}
}
