package redischeck

import (
	"engine/api"
	"strings"
	"testing"
)

func TestCheckRulesVersionBoundary(t *testing.T) {
	for _, version := range []int{0, -1, 2, RulesVersion} {
		cfg := Config{Version: version}
		_, _, err := Check("SET app:k v", cfg)
		if (err == nil) != (version == RulesVersion) {
			t.Fatalf("version %d: %v", version, err)
		}
	}
	for _, role := range []*api.AuditRole{nil, {}, {RedisRules: api.RedisRules{Version: 2}}} {
		_, _, err := Check("SET app:k v", ConfigFromAPI(role, ModeWrite))
		if err == nil || !strings.Contains(err.Error(), "version") {
			t.Fatalf("invalid version accepted: %v", err)
		}
	}
	role := &api.AuditRole{RedisRules: api.RedisRules{Version: RulesVersion}}
	cfg := ConfigFromAPI(role, ModeWrite)
	if cfg.Version != RulesVersion {
		t.Fatalf("version lost: %+v", cfg)
	}
	cfg.Levels = map[string]string{"RedisRequireTTL": "observe"}
	if _, _, err := Check("SET app:k v", cfg); err == nil {
		t.Fatal("unknown rule level key accepted")
	}
}
