package service

import (
	"encoding/json"
	"engine/api"
	"strings"
	"testing"
)

func TestRewritePostgresRuleKeys(t *testing.T) {
	ids := map[string]string{}
	for _, rule := range api.PostgresCatalog() {
		ids[rule.Reference] = rule.ID
	}
	var value any
	d := json.NewDecoder(strings.NewReader(`{"audit_role":{"postgres":{"PostgresSelectStar":true,"RuleEnabled":{"PG-QRY-008":false},"RuleLevel":{"PG-QRY-008":"observe","PostgresMaxPlanCost":"warn"},"PostgresMaxPlanRows":9007199254740991}},"other":{"RuleLevel":{"DMLWhere":"error"}}}`))
	d.UseNumber()
	if err := d.Decode(&value); err != nil {
		t.Fatal(err)
	}
	if !rewritePostgresRuleKeys(value, ids) {
		t.Fatal("legacy keys were not migrated")
	}
	node := value.(map[string]any)["audit_role"].(map[string]any)["postgres"].(map[string]any)
	if node["RuleEnabled"].(map[string]any)["PostgresSelectStar"] != false {
		t.Fatal("explicit catalog switch was overwritten by duplicate legacy field")
	}
	levels := node["RuleLevel"].(map[string]any)
	if levels["PostgresSelectStar"] != "observe" || levels["PostgresScanCost"] != "warn" {
		t.Fatalf("severity was lost: %+v", levels)
	}
	if node["PostgresMaxPlanRows"] != json.Number("9007199254740991") {
		t.Fatal("numeric precision was lost")
	}
	if rewritePostgresRuleKeys(value, ids) {
		t.Fatal("migration is not idempotent")
	}
	encoded, _ := json.Marshal(value)
	if strings.Contains(string(encoded), "PG-QRY-") || strings.Contains(string(encoded), `"PostgresSelectStar":true`) {
		t.Fatalf("obsolete keys retained: %s", encoded)
	}
}
