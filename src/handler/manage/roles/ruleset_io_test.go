package roles

import (
	"Yearning-go/src/model"
	"encoding/json"
	"engine/api"
	"engine/ruleset"
	"strings"
	"testing"
)

func TestRuleCatalogComplete(t *testing.T) {
	all, err := ruleCatalog()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != len(api.Engines()) {
		t.Fatal("missing engines")
	}
	wire, err := json.Marshal(all)
	if err != nil || strings.Contains(string(wire), "audit_role_field") || !strings.Contains(string(wire), "max_affect_rows") || !strings.Contains(string(wire), `"require_enabled":true`) {
		t.Fatalf("invalid public metadata: %v", err)
	}
	for i, e := range api.Engines() {
		m := all[i]
		if m.DBType != e.DBType || m.Name != e.Name || string(m.Dialect) != e.Kind || len(m.Rules) == 0 {
			t.Fatal("catalog mismatch", e.Kind)
		}
		r := map[string]bool{}
		for _, entry := range m.Rules {
			if entry.ID == "" || r[entry.ID] || entry.Category == "" || len(entry.AllowedLevels) == 0 {
				t.Fatalf("invalid editor schema: %s/%s", m.Dialect, entry.ID)
			}
			r[entry.ID] = true
		}
	}
}
func TestDefinitionOnlyImportExport(t *testing.T) {
	for _, e := range api.Engines() {
		t.Run(e.Kind, func(t *testing.T) {
			def, err := ruleset.FromRole(ruleset.Dialect(e.Kind), &api.AuditRole{HBaseRules: api.HBaseRules{ForceMask: true}})
			if err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(def)
			if err != nil {
				t.Fatal(err)
			}
			row, err := parseRuleSetImport(raw, e.Kind)
			if err != nil {
				t.Fatal(err)
			}
			if row.DefaultKey != nil || row.ID != 0 || row.Dialect != e.Kind || row.Scope != "data_source" {
				t.Fatalf("forged identity %+v", row)
			}
			row.DefaultKey = &e.Kind
			exported, err := ruleSetExportFromRule(row)
			if err != nil {
				t.Fatal(err)
			}
			data, _ := json.Marshal(exported)
			if strings.Contains(string(data), "default_key") || strings.Contains(string(data), "audit_role") {
				t.Fatal("leaked storage metadata")
			}
			if _, err := parseRuleSetImport(data, e.Kind); err != nil {
				t.Fatal(err)
			}
			for _, bad := range []string{`{"definition":` + string(raw) + `}`, `{"audit_role":{}}`, `{"default_key":"mysql",` + string(raw[1:]), `{"scope":"global",` + string(raw[1:])} {
				if _, err := parseRuleSetImport([]byte(bad), e.Kind); err == nil {
					t.Fatal("accepted invalid import", bad)
				}
			}
		})
	}
}
func TestHBaseDefinitionImport(t *testing.T) {
	const def = `{"dialect":"hbase","scope":"data_source","rules":[{"id":"HBaseAllowedTables","enabled":true,"level":"error","params":{"tables":"events"}},{"id":"HBaseRequireLimit","enabled":false,"level":"observe"}]}`
	row, err := parseRuleSetImport([]byte(def), "hbase")
	if err != nil {
		t.Fatal(err)
	}
	exported, err := ruleSetExportFromRule(row)
	if err != nil || len(exported.Rules) != 2 || exported.Rules[1].Level != ruleset.LevelObserve || exported.Rules[1].Enabled {
		t.Fatal("lost disabled rule or level", err)
	}
	for _, bad := range []string{strings.Replace(def, `"enabled":false`, `"enabled":false,"reason":"removed"`, 1), strings.Replace(def, `"tables":"events"`, `"tables":"events","tables":"users"`, 1), strings.Replace(def, `"events"`, `"*"`, 1), strings.Replace(def, `"data_source"`, `"global"`, 1)} {
		if _, err := parseRuleSetImport([]byte(bad), "hbase"); err == nil {
			t.Fatal(bad)
		}
	}
	for _, target := range []string{"", "unknown", "mongodb"} {
		if _, err := parseRuleSetImport([]byte(def), target); err == nil {
			t.Fatal("accepted target", target)
		}
	}
	if _, err := ruleSetExportFromRule(&model.CoreRules{Dialect: "mysql", Scope: "data_source", Definition: model.JSON(def)}); err == nil {
		t.Fatal("exported mismatched policy")
	}
}
