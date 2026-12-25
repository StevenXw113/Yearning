package server

import (
	"engine/api"
	"engine/internal/redischeck"
	"testing"
)

func TestAdvisoriesLeaveHardChecksIntact(t *testing.T) {
	test := &api.DataSource{TestAdvisory: true, SourceID: "t"}
	for _, src := range []*api.DataSource{nil, {TestAdvisory: true}, {SourceID: "p", TestAdvisory: true, Production: true}, test} {
		rec := &api.Record{Level: 1, RuleIDs: []string{"Style"}, Error: "policy"}
		advisePolicy(src, rec)
		if (rec.Level == 2) != (src == test) || rec.Error != "policy" {
			t.Fatal("policy changed outside test or evidence lost")
		}
	}
	for _, rec := range []*api.Record{{Level: 1, RequiresDBAApproval: true}, {Level: 1, RuleIDs: []string{"SQLPolicySyntax"}}, {Level: 1, DorisFindings: []api.DorisFinding{{Status: "UNKNOWN", Action: "DENY"}}}} {
		advisePolicy(test, rec)
		if rec.Level != 1 {
			t.Fatal("hard check downgraded")
		}
	}
	hits := []redischeck.Finding{{Rule: "RedisDbScope", Level: redischeck.LevelError}, {Rule: "RedisCommandSyntax", Level: redischeck.LevelError}, {Rule: "Style", Level: redischeck.LevelError}}
	redisReview(test, hits)
	if hits[0].Level != redischeck.LevelError || hits[1].Level != redischeck.LevelError || hits[2].Level != redischeck.LevelWarn {
		t.Fatal("bad redis policy")
	}
	for _, cmd := range []string{"SET x", "GET x"} {
		if checkRedis(&api.CheckRequest{Sql: cmd, Schema: "db0", Mode: "write", Source: test}).Ok {
			t.Fatal("invalid command accepted")
		}
	}
}
func TestPostgresAdvisoryRulesAreRequestLocal(t *testing.T) {
	role := &api.AuditRole{}
	cfg := &role.PostgresRules
	cfg.RuleEnabled = map[string]bool{}
	cfg.RuleLevel = map[string]string{}
	for _, r := range api.PostgresCatalog() {
		cfg.RuleEnabled[r.ID] = true
		cfg.RuleLevel[r.ID] = "error"
	}
	got := postgresReviewRules(&api.DataSource{SourceID: "t", TestAdvisory: true}, role)
	var warnings int
	for _, r := range api.PostgresCatalog() {
		if cfg.RuleLevel[r.ID] != "error" {
			t.Fatal("mutated shared policy")
		}
		if got.RuleLevel[r.ID] == "warn" {
			warnings++
			if r.RequiresDBAApproval || r.Category == "security" {
				t.Fatal("mandatory policy downgraded")
			}
		}
	}
	if warnings == 0 {
		t.Fatal("no warnings")
	}
}
