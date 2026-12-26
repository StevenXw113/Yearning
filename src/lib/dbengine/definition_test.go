package dbengine

import (
	json "encoding/json/v2"
	"testing"

	"Yearning-go/src/model"
	"engine/api"
	"engine/ruleset"
)

func TestHBaseDefaultCannotGrantPermissions(t *testing.T) {
	key := "hbase"
	rule := model.CoreRules{Dialect: key, Scope: "data_source", Definition: model.JSON(`{"dialect":"hbase","scope":"data_source","rules":[
 {"id":"HBaseAllowedClusters","enabled":true,"level":"error","params":{"clusters":"demo"}},
 {"id":"HBaseAllowSetBalancer","enabled":true,"level":"error"}]}`)}
	if _, role, err := ResolveDefinition(model.DBTypeHBase, &rule); err != nil || !role.HBaseRules.AllowSetBalancer {
		t.Fatalf("custom permission: %v", err)
	}
	rule.DefaultKey = &key
	if _, _, err := ResolveDefinition(model.DBTypeHBase, &rule); err == nil {
		t.Fatal("default granted cluster administration")
	}
	rule.Definition = model.JSON(`{"dialect":"hbase","scope":"data_source","rules":[{"id":"HBaseAllowPut","enabled":false,"level":"error"},{"id":"HBaseForceMask","enabled":true,"level":"error"}]}`)
	if _, role, err := ResolveDefinition(model.DBTypeHBase, &rule); err != nil || !role.HBaseRules.ForceMask {
		t.Fatalf("read policy: %v", err)
	}
}

func TestResolveDefinitionEnforcesDialectAndFormat(t *testing.T) {
	key := "mongodb"
	valid := model.CoreRules{Dialect: key, Scope: "data_source", Definition: model.JSON(`{"dialect":"mongodb","scope":"data_source","rules":[{"id":"mongo.collection.drop","enabled":true,"level":"error"}]}`)}
	if def, role, err := ResolveDefinition(model.DBTypeMongoDB, &valid); err != nil || def == nil || role == nil || !role.MongoForbidDropCollection {
		t.Fatalf("MongoDB policy: %v", err)
	}
	for name, change := range map[string]func(*model.CoreRules){
		"missing dialect":    func(r *model.CoreRules) { r.Dialect = "" },
		"wrong scope":        func(r *model.CoreRules) { r.Scope = "global" },
		"wrong default key":  func(r *model.CoreRules) { k := "mysql"; r.DefaultKey = &k },
		"missing definition": func(r *model.CoreRules) { r.Definition = nil },
		"inner dialect": func(r *model.CoreRules) {
			r.Definition = model.JSON(`{"dialect":"hbase","scope":"data_source","rules":[{"id":"HBaseForceMask","enabled":true,"level":"error"}]}`)
		},
		"inner scope": func(r *model.CoreRules) {
			r.Definition = model.JSON(`{"dialect":"mongodb","scope":"global","rules":[]}`)
		},
		"missing enabled": func(r *model.CoreRules) {
			r.Definition = model.JSON(`{"dialect":"mongodb","scope":"data_source","rules":[{"id":"mongo.collection.drop","level":"error"}]}`)
		},
		"unknown rule": func(r *model.CoreRules) {
			r.Definition = model.JSON(`{"dialect":"mongodb","scope":"data_source","rules":[{"id":"unknown","enabled":true,"level":"error"}]}`)
		},
	} {
		t.Run(name, func(t *testing.T) {
			row := valid
			change(&row)
			if _, _, err := ResolveDefinition(model.DBTypeMongoDB, &row); err == nil {
				t.Fatal("accepted invalid rule set")
			}
		})
	}
}

func TestSQLDefinitionIsRequiredAndCompiled(t *testing.T) {
	d, err := ruleset.FromRole(ruleset.DialectMySQL, &api.AuditRole{MaxAffectRows: 37, DmlWhere: true, DdlEnableDropTable: true, DmlAllowLimitStmt: true})
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	key := "mysql"
	row := model.CoreRules{Dialect: key, DefaultKey: &key, Scope: "data_source", Definition: data}
	if def, role, err := ResolveDefinition(0, &row); err != nil || def == nil || role == nil || !role.DmlWhere || !role.DdlEnableDropTable || !role.DmlAllowLimitStmt || role.DdlEnableDropDatabase || role.MaxAffectRows != 37 {
		t.Fatalf("SQL definition not compiled: %v", err)
	}
}
