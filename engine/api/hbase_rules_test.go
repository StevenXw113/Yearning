package api

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestHBaseThresholdContract(t *testing.T) {
	for _, tc := range []struct {
		id       string
		min, max int
	}{
		{"HBaseMaxScanRows", 1, 100}, {"HBaseMinPrefixBytes", 1, 4096}, {"HBaseMaxColumns", 1, 16},
		{"HBaseMaxScanCells", 1, 1000}, {"HBaseMaxPutValueBytes", 1, 65536},
		{"HBaseMaxFamilyVersions", 1, 10}, {"HBaseMaxFamilyTTLSeconds", 60, 31536000},
	} {
		if lo, hi := HBaseRuleRange(tc.id); lo != tc.min || hi != tc.max {
			t.Errorf("%s range %d..%d", tc.id, lo, hi)
		}
		for _, n := range []int{-1, 0, tc.min - 1, tc.min, tc.max, tc.max + 1} {
			text := fmt.Sprintf(`{"%s":%d}`, tc.id, n)
			var rules HBaseRules
			if err := json.Unmarshal([]byte(text), &rules); err != nil {
				t.Fatal(err)
			}
			valid := n == 0 || (n >= tc.min && n <= tc.max)
			if err := rules.Validate(); (err == nil) != valid {
				t.Errorf("Validate %s: %v", text, err)
			}
			var role AuditRole
			if err := json.Unmarshal([]byte(`{"hbase":`+text+`}`), &role); (err == nil) != valid {
				t.Errorf("decode %s: %v", text, err)
			}
			if valid && rules.HasPolicy() != (n != 0) {
				t.Errorf("policy activation %s", text)
			}
		}
	}
	data, err := json.Marshal(HBaseRules{})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"HBaseMaxScanCells", "HBaseMaxPutValueBytes", "HBaseMaxFamilyVersions", "HBaseMaxFamilyTTLSeconds"} {
		if strings.Contains(string(data), id) {
			t.Errorf("serialized unset %s", id)
		}
	}
}

func TestHBaseLevelContract(t *testing.T) {
	for _, id := range []string{"HBaseForbidScan", "HBaseRequireLimit", "HBaseMinPrefixBytes", "HBaseMaxScanRows", "HBaseMaxColumns", "HBaseMaxScanCells"} {
		if got := HBaseRuleLevels(id); !slices.Equal(got, []string{"error", "warn", "observe"}) {
			t.Errorf("%s: %v", id, got)
		}
		for _, level := range []string{"error", "warn", "observe", "off"} {
			var role AuditRole
			err := json.Unmarshal([]byte(fmt.Sprintf(`{"hbase":{"RuleLevel":{"%s":"%s"}}}`, id, level)), &role)
			if (err == nil) != (level != "off") {
				t.Errorf("%s %s: %v", id, level, err)
			}
		}
	}
	for _, id := range []string{"HBaseMaxPutValueBytes", "HBaseMaxFamilyVersions", "HBaseMaxFamilyTTLSeconds", "HBaseForceMask", "HBaseAllowedTables", "HBaseAllowPut"} {
		if got := HBaseRuleLevels(id); !slices.Equal(got, []string{"error"}) {
			t.Errorf("%s: %v", id, got)
		}
		for _, level := range []string{"error", "warn", "observe"} {
			if err := (HBaseRules{RuleLevels: map[string]string{id: level}}).Validate(); err == nil {
				t.Errorf("accepted override %s %s", id, level)
			}
		}
	}
}

func TestHBaseGrantDependencies(t *testing.T) {
	for _, tc := range []struct{ grants, lists []string }{
		{[]string{"Put", "DeleteVersion", "CreateTable", "AddFamily", "DropTable", "TruncateTable", "DropFamily", "ModifyFamily"}, []string{"HBaseAllowedTables", "HBaseAllowedFamilies"}},
		{[]string{"Grant", "Revoke"}, []string{"HBaseAllowedTables", "HBaseAllowedFamilies", "HBaseAllowedPrincipals"}},
		{[]string{"CreateNamespace", "ModifyNamespace", "DropNamespace"}, []string{"HBaseAllowedNamespaces"}},
		{[]string{"SetBalancer", "SetNormalizer"}, []string{"HBaseAllowedClusters"}},
	} {
		for _, op := range tc.grants {
			id := "HBaseAllow" + op
			if got := HBaseRuleRequires(id); !slices.Equal(got, tc.lists) {
				t.Errorf("%s: %v", id, got)
			}
			for _, missing := range append(slices.Clone(tc.lists), "") {
				config := map[string]any{id: true}
				for _, list := range tc.lists {
					if list != missing {
						config[list] = "demo"
					}
				}
				data, err := json.Marshal(config)
				if err != nil {
					t.Fatal(err)
				}
				var role AuditRole
				err = json.Unmarshal([]byte(`{"hbase":`+string(data)+`}`), &role)
				if (err == nil) != (missing == "") {
					t.Errorf("%s missing %s: %v", id, missing, err)
				}
			}
		}
	}
	if len(HBaseRuleRequires("HBaseMaxPutValueBytes")) != 0 {
		t.Error("a threshold must not require a grant")
	}
	if lo, hi := HBaseRuleRange("HBaseAllowPut"); lo != 0 || hi != 0 {
		t.Error("grant has numeric range")
	}
}

func TestValidateHBaseAllowlist(t *testing.T) {
	var names []string
	for i := range 100 {
		names = append(names, fmt.Sprintf("entry%d", i))
	}
	hundred := strings.Join(names, ",")
	for _, tc := range []struct {
		id  string
		max int
	}{
		{"HBaseAllowedPrincipals", 64}, {"HBaseAllowedNamespaces", 50}, {"HBaseAllowedClusters", 128},
		{"HBaseAllowedTables", 128}, {"HBaseAllowedFamilies", 127},
	} {
		for _, value := range []string{hundred, strings.Repeat("x", tc.max)} {
			if err := ValidateHBaseAllowlist(tc.id, value); err != nil {
				t.Errorf("valid %s: %v", tc.id, err)
			}
		}
		for _, value := range []string{"", ",secret", "secret,", "secret,secret", "secret,*", "secret, x", "secret:table", hundred + ",extra", strings.Repeat("x", tc.max+1)} {
			if err := ValidateHBaseAllowlist(tc.id, value); err == nil || strings.Contains(err.Error(), "secret") {
				t.Errorf("invalid %s, error: %v", tc.id, err)
			}
			if value != "" {
				var rules HBaseRules
				if err := json.Unmarshal([]byte(fmt.Sprintf(`{"%s":%q}`, tc.id, value)), &rules); err != nil {
					t.Fatal(err)
				}
				if err := rules.Validate(); err == nil {
					t.Errorf("runtime accepted invalid %s", tc.id)
				}
			}
		}
	}
	for _, ns := range []string{"hbase", "HBase", "default", "demo.name", "demo-name"} {
		if err := ValidateHBaseAllowlist("HBaseAllowedNamespaces", ns); err == nil {
			t.Errorf("accepted namespace %q", ns)
		}
	}
	if err := ValidateHBaseAllowlist("HBaseAllowPut", "events"); err == nil {
		t.Error("accepted unknown allowlist ID")
	}
}
