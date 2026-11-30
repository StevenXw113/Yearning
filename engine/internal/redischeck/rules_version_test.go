package redischeck

import (
	"strings"
	"testing"

	"engine/api"
)

// TestCheckAcceptsConfigWithoutVersion 规则配置不再带版本字段：缺省配置可直接审核，
// 但未知规则级别键仍然拒绝。
func TestCheckAcceptsConfigWithoutVersion(t *testing.T) {
	for _, role := range []*api.AuditRole{nil, {}, {RedisRules: api.RedisRules{RedisRequireTtl: true}}} {
		if _, _, err := Check("SET app:k v", ConfigFromAPI(role, ModeWrite)); err != nil {
			t.Fatalf("config without version rejected: %v", err)
		}
	}
	cfg := ConfigFromAPI(&api.AuditRole{}, ModeWrite)
	cfg.Levels = map[string]string{"RedisRequireTTL": "observe"}
	if _, _, err := Check("SET app:k v", cfg); err == nil || !strings.Contains(err.Error(), "unknown rule level key") {
		t.Fatalf("unknown rule level key accepted: %v", err)
	}
}
