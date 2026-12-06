package api

import "testing"

func TestPostgresParameterBounds(t *testing.T) {
	for _, cfg := range []PostgresRules{
		{PostgresMaxWorkMemKB: 63}, {PostgresMaxWorkMemKB: 1048577},
		{PostgresMaxTempFileKB: 2147483648}, {PostgresLockTimeoutMS: 600001},
		{PostgresMaxResultRows: -1}, {PostgresMaxPlanCost: 9007199254740992},
	} {
		if ValidatePostgresRules(cfg) == nil {
			t.Fatalf("invalid parameter accepted: %+v", cfg)
		}
	}
	for _, cfg := range []PostgresRules{{}, {PostgresMaxWorkMemKB: 64}, {PostgresMaxTempFileKB: 2147483647}, {PostgresLockTimeoutMS: 600000}, {PostgresMaxPlanCost: 9007199254740991}} {
		if err := ValidatePostgresRules(cfg); err != nil {
			t.Fatalf("valid parameter rejected: %v", err)
		}
	}
}

func TestPostgresRuntimePolicyLevel(t *testing.T) {
	for _, id := range []string{"PostgresAuditEvidence", "PostgresInstanceHealth", "PostgresTransactionAge"} {
		for _, level := range []string{"", "error", "warn", "observe"} {
			for _, enabled := range []bool{false, true} {
				cfg := PostgresRules{RuleEnabled: map[string]bool{id: enabled}, RuleLevel: map[string]string{id: level}}
				if got, want := PostgresRuleBlocks(cfg, id), enabled && (level == "" || level == "error"); got != want {
					t.Fatalf("%s enabled=%v level=%s: got %v want %v", id, enabled, level, got, want)
				}
			}
		}
	}
}
