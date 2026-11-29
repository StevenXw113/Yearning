package server

import (
	"context"
	"engine/api"
	"strings"
	"testing"
)

func TestRuleVersionRefusalBeforeConnection(t *testing.T) {
	for _, kind := range []string{"mongodb", "redis"} {
		for _, version := range []int{0, -1, 2} {
			rules := &api.AuditRole{MongoRules: api.MongoRules{Version: version}, RedisRules: api.RedisRules{Version: version}}
			testOperationalRuleRefusal(t, kind, rules, "version")
		}
		testOperationalRuleRefusal(t, kind, nil, "version")
		rules := &api.AuditRole{MongoRules: api.MongoRules{Version: 1, RuleLevels: map[string]string{"MongoTypo": "observe"}}, RedisRules: api.RedisRules{Version: 1, RuleLevels: map[string]string{"RedisTypo": "observe"}}}
		testOperationalRuleRefusal(t, kind, rules, "unknown rule")
		rules = &api.AuditRole{MongoRules: api.MongoRules{Version: 1, RuleLevels: map[string]string{"MongoForbidWhere": "off"}}, RedisRules: api.RedisRules{Version: 1, RuleLevels: map[string]string{"RedisRequireTtl": "off"}}}
		testOperationalRuleRefusal(t, kind, rules, "level")
		rules = &api.AuditRole{MongoRules: api.MongoRules{Version: 1, MongoMaxAffectRows: -1}, RedisRules: api.RedisRules{Version: 1, RedisMaxReadElements: -1}}
		testOperationalRuleRefusal(t, kind, rules, "negative")
	}
}
func testOperationalRuleRefusal(t *testing.T, kind string, rules *api.AuditRole, message string) {
	t.Helper()
	sql := "SET app:k v"
	if kind == "mongodb" {
		sql = `{"insert":"users","documents":[{"a":1}]}`
	}
	source := &api.DataSource{Kind: kind}
	check, err := NewEngine().Check(context.Background(), &api.CheckRequest{Source: source, Sql: sql, Schema: "db0", Rule: rules})
	if err != nil || check.Ok || !strings.Contains(check.Error, message) {
		t.Fatalf("check %s: %+v %v", kind, check, err)
	}
	exec, err := NewEngine().Exec(context.Background(), &api.ExecRequest{Source: source, Order: &api.Order{Sql: sql, DataBase: "db0"}, Rules: rules})
	if err != nil || exec.Ok || !strings.Contains(exec.Error, message) || exec.ExecutionState != "not_started" || !exec.AffectedKnown || exec.Affected != 0 || len(exec.Records) != 1 || exec.Records[0].ExecutionState != "not_started" || exec.RecoveryPlan != "" {
		t.Fatalf("exec %s: %+v %v", kind, exec, err)
	}
}
