package customrule

import (
	"Yearning-go/src/model"
	"testing"
)

func TestOnlyTrustedTestSourceDowngradesRules(t *testing.T) {
	rules := []model.CoreCustomRule{{Name: "fixture", Level: "error", Pattern: "UPDATE"}}
	for _, src := range []*model.CoreDataSource{nil, {EnvironmentTag: "test", IsProduction: true}, {EnvironmentTag: "production"}, {EnvironmentTag: "test"}} {
		hits := Review("UPDATE t SET v=1", rules, src)
		if len(hits) != 1 || (hits[0].Level == 2) != model.TestChangeExempt(src) || hits[0].Error == "" {
			t.Fatal("missing or incorrectly downgraded rule")
		}
	}
	if rules[0].Level != "error" {
		t.Fatal("mutated configured severity")
	}
}
