package model

import "testing"

func TestProductionAuditRequired(t *testing.T) {
	old := GloOther.Swap(&Other{ProductionAuditTags: []string{"prod", "staging"}})
	defer GloOther.Store(old)

	cases := []struct {
		name   string
		source *CoreDataSource
		want   bool
	}{
		{"nil 不触发", nil, false},
		{"空标签兼容 IsProduction=true", &CoreDataSource{IsProduction: true}, true},
		{"空标签兼容 IsProduction=false", &CoreDataSource{IsProduction: false}, false},
		{"命中自定义标签（大小写与空白容错）", &CoreDataSource{EnvironmentTag: " Prod "}, true},
		{"未命中自定义标签", &CoreDataSource{EnvironmentTag: "test"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := ProductionAuditRequired(c.source); got != c.want {
				t.Fatalf("ProductionAuditRequired() = %v, want %v", got, c.want)
			}
		})
	}
}

func TestExemptionRequiresUnambiguousTestSource(t *testing.T) {
	old := GloOther.Swap(&Other{})
	defer GloOther.Store(old)
	for _, tag := range []string{"", "pre-production", "production", "staging", "dev", "test-prod"} {
		if TestChangeExempt(&CoreDataSource{EnvironmentTag: tag, IDC: "test"}) {
			t.Fatal(tag)
		}
	}
	if !TestChangeExempt(&CoreDataSource{EnvironmentTag: " Test "}) || TestChangeExempt(&CoreDataSource{EnvironmentTag: "test", IsProduction: true}) {
		t.Fatal("wrong test protection")
	}
	GloOther.Store(&Other{ProductionAuditTags: []string{"TEST"}})
	if !IsTestEnvironment(&CoreDataSource{EnvironmentTag: " Test "}) || TestChangeExempt(&CoreDataSource{EnvironmentTag: "test"}) {
		t.Fatal("production enforcement ignored")
	}
	if !(RiskPolicy{}).Defaults().Valid() || (RiskPolicy{High: 50, Critical: 50, DBAFrom: 2}).Valid() || (RiskPolicy{High: 1, Critical: 2, DBAFrom: 5}).Valid() {
		t.Fatal("invalid risk policy validation")
	}
}
