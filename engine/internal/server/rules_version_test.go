package server

import (
	"context"
	"strings"
	"testing"

	"engine/api"
)

func TestOperationalRuleRefusalBeforeConnection(t *testing.T) {
	for _, kind := range []string{"mongodb", "redis"} {
		cases := []struct {
			rules   *api.AuditRole
			message string
		}{
			{&api.AuditRole{MongoRules: api.MongoRules{RuleLevels: map[string]string{"MongoTypo": "observe"}}, RedisRules: api.RedisRules{RuleLevels: map[string]string{"RedisTypo": "observe"}}}, "unknown rule"},
			{&api.AuditRole{MongoRules: api.MongoRules{RuleLevels: map[string]string{"MongoForbidWhere": "off"}}, RedisRules: api.RedisRules{RuleLevels: map[string]string{"RedisRequireTtl": "off"}}}, "level"},
			{&api.AuditRole{MongoRules: api.MongoRules{MongoMaxAffectRows: -1}, RedisRules: api.RedisRules{RedisMaxReadElements: -1}}, "negative"},
		}
		for _, tc := range cases {
			testOperationalRuleRefusal(t, kind, tc.rules, tc.message)
		}
	}
}

func testOperationalRuleRefusal(t *testing.T, kind string, rules *api.AuditRole, message string) {
	t.Helper()
	sql := "SET app:k v"
	if kind == "mongodb" {
		sql = `{"insert":"users","documents":[{"a":1}]}`
	}
	source := &api.DataSource{Kind: kind}
	check, err := NewEngine().Check(context.Background(), &api.CheckRequest{Source: source, Sql: sql, Schema: "db0", RuleSet: rules})
	if err != nil || check.Ok || !strings.Contains(check.Error, message) {
		t.Fatalf("check %s: %+v %v", kind, check, err)
	}
	exec, err := NewEngine().Exec(context.Background(), &api.ExecRequest{Source: source, Order: &api.Order{Sql: sql, DataBase: "db0"}, RuleSet: rules})
	if err != nil || exec.Ok || !strings.Contains(exec.Error, message) || exec.ExecutionState != "not_started" || !exec.AffectedKnown || exec.Affected != 0 || len(exec.Records) != 1 || exec.Records[0].ExecutionState != "not_started" || exec.RecoveryPlan != "" {
		t.Fatalf("exec %s: %+v %v", kind, exec, err)
	}
}

// TestNilRuleSetRejectedBeforeConnection 规则集为空时必须显式拒绝，不能静默零配置放行。
func TestNilRuleSetRejectedBeforeConnection(t *testing.T) {
	for _, kind := range []string{"mongodb", "redis"} {
		source := &api.DataSource{Kind: kind}
		check, err := NewEngine().Check(context.Background(), &api.CheckRequest{Source: source, Sql: "SET app:k v", Schema: "db0"})
		if err != nil || check.Ok || !strings.Contains(check.Error, "规则集为空") {
			t.Fatalf("check %s: nil RuleSet 应被拒绝: %+v %v", kind, check, err)
		}
		exec, err := NewEngine().Exec(context.Background(), &api.ExecRequest{Source: source, Order: &api.Order{Sql: "SET app:k v", DataBase: "db0"}})
		if err != nil || exec.Ok || !strings.Contains(exec.Error, "规则集为空") {
			t.Fatalf("exec %s: nil RuleSet 应被拒绝: %+v %v", kind, exec, err)
		}
	}
	if err := api.ValidateRules("mysql", nil); err == nil || !strings.Contains(err.Error(), "规则集为空") {
		t.Fatalf("ValidateRules(kind, nil) 应拒绝: %v", err)
	}
}
