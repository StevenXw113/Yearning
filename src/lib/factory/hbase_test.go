package factory

import (
	"testing"

	"Yearning-go/src/model"
	"engine/api"
)

func TestHBaseUnboundPolicy(t *testing.T) {
	key := "hbase"
	def := model.CoreRules{ID: 2, DefaultKey: &key, Dialect: key, Scope: "data_source", Definition: model.JSON(`{"dialect":"hbase","scope":"data_source","rules":[{"id":"HBaseForbidScan","enabled":true,"level":"error"}]}`)}
	ruleStore(t, &def)
	s := &model.CoreDataSource{DBType: model.DBTypeHBase, IsQuery: 1, Connection: &api.ConnectionConfig{HBase: &api.HBaseConnectionConfig{}}}
	d, role, err := CheckDataSourceRuleSet(s)
	if err != nil || d == nil || role == nil || !role.HBaseRules.ForbidScan {
		t.Fatal("HBase read policy not compiled", err)
	}
	for _, access := range []string{"admin", "dml", "ddl"} {
		s.Connection.HBase.Access = access
		if _, _, err := CheckDataSourceRuleSet(s); err == nil {
			t.Fatal("unbound HBase change accepted", access)
		}
	}
	s.IsQuery = 0
	s.RuleId = 2
	if _, _, err := CheckDataSourceRuleSet(s); err == nil {
		t.Fatal("change source referenced default by ID")
	}
	def.DefaultKey = nil
	def.Definition = model.JSON(`{"dialect":"hbase","scope":"data_source","rules":[{"id":"HBaseAllowedTables","enabled":true,"level":"error","params":{"tables":"demo"}},{"id":"HBaseAllowedFamilies","enabled":true,"level":"error","params":{"families":"cf"}},{"id":"HBaseAllowPut","enabled":true,"level":"error"}]}`)
	s.Connection.HBase.Access = "dml"
	if _, policy, err := CheckDataSourceRuleSet(s); err != nil || policy == nil || !policy.AllowPut {
		t.Fatalf("explicit HBase policy rejected: %v", err)
	}
}
