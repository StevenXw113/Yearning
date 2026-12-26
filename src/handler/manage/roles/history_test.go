package roles

import (
	"encoding/json"
	"strings"
	"testing"

	"Yearning-go/src/model"

	"engine/ruleset"
)

func TestRuleHistoryRoundTrip(t *testing.T) {
	d := "mongodb"
	rule := model.CoreRules{ID: 42, Version: 3, DefaultKey: &d, Desc: "db", Dialect: d, Scope: "data_source", Definition: model.JSON(`{"dialect":"mongodb","scope":"data_source","settings":{"max_affect_rows":100},"rules":[{"id":"mongo.multi_write","enabled":true,"level":"error"},{"id":"mongo.collection.drop","enabled":false,"level":"warn"}]}`)}
	raw, _ := json.Marshal(rule)
	restored, err := restoreRuleSetFromHistory(raw)
	if err != nil {
		t.Fatal(err)
	}
	if restored.DefaultKey == nil || *restored.DefaultKey != d || restored.Version != 3 || restored.ID != 42 {
		t.Fatal("metadata lost")
	}
	def, err := ruleset.DecodeStrict(restored.Definition)
	if err != nil || !def.Enabled("mongo.multi_write") || def.Enabled("mongo.collection.drop") || len(def.Rules) != 2 || def.Rules[1].Level != ruleset.LevelWarn {
		t.Fatal("definition changed", err)
	}
	for _, bad := range []string{"null", "{}", `{"audit_role":{}}`, strings.Replace(string(raw), "mongo.multi_write", "mongo.future_rule", 1)} {
		if _, err := restoreRuleSetFromHistory([]byte(bad)); err == nil {
			t.Fatal("accepted invalid history", bad)
		}
	}
}
