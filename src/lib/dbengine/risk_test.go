package dbengine

import (
	"Yearning-go/src/model"
	"encoding/json"
	"engine/api"
	"math"
	"slices"
	"strings"
	"testing"
)

func TestRiskFromReviewEvidence(t *testing.T) {
	old := model.GloOther.Swap(&model.Other{RiskPolicy: model.RiskPolicy{High: 10, Critical: 20, DBAFrom: 3}})
	defer model.GloOther.Store(old)
	for _, tc := range []struct {
		name    string
		records []*api.Record
		level   int
		impact  string
		dba     bool
	}{
		{"known zero", []*api.Record{{AffectedKnown: true}}, 1, `"0"`, false},
		{"legacy zero unknown", []*api.Record{{}}, 2, "null", false},
		{"unknown despite potential count", []*api.Record{{Affected: 5, AffectUnit: "row"}}, 2, "null", false},
		{"warning", []*api.Record{{AffectRows: 5, Level: 2}}, 2, `"5"`, false},
		{"cumulative", []*api.Record{{AffectRows: 3}, {AffectedKnown: true, Affected: 7, AffectUnit: "row"}}, 3, `"10"`, true},
		{"partial cannot lower severity", []*api.Record{{AffectRows: 20}, {}}, 4, "null", true},
		{"different units", []*api.Record{{AffectRows: 3}, {AffectedKnown: true, Affected: 7, AffectUnit: "key"}}, 2, "null", false},
		{"overflow", []*api.Record{{AffectedKnown: true, Affected: math.MaxUint64}, {AffectRows: 1}}, 4, "null", true},
		{"independent marker", []*api.Record{{AffectRows: 1}, {Level: 1, RequiresDBAApproval: true}}, 3, `"1"`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := &model.CoreDataSource{RuleId: 2}
			order := &model.CoreSqlOrder{SQL: "UPDATE app.orders SET v='hidden_value' WHERE id=4", Type: 1, Table: "forged_object"}
			if err := BindChange(order, src); err != nil {
				t.Fatal(err)
			}
			if err := AssessChange(order, src, &api.AuditRole{MaxAffectRows: 37}, nil, tc.records, nil); err != nil {
				t.Fatal(err)
			}
			var summary riskSnapshot
			if err := json.Unmarshal(order.RiskSnapshot, &summary); err != nil {
				t.Fatal(err)
			}
			if order.RiskLevel != tc.level || order.RequiresDBAApproval != tc.dba || !strings.Contains(string(order.RiskSnapshot), `"impact":`+tc.impact) || !slices.Equal(summary.Objects, []string{"app.orders"}) || len(summary.RulesDigest) != 64 || len(order.ReviewRules) == 0 {
				t.Fatalf("level=%d snapshot=%s", order.RiskLevel, order.RiskSnapshot)
			}
		})
	}
}

func TestReviewDoesNotTrustClientOrExposeEvidence(t *testing.T) {
	old := model.GloOther.Swap(&model.Other{RiskPolicy: model.RiskPolicy{DBAFrom: 2}})
	defer model.GloOther.Store(old)
	src := &model.CoreDataSource{DBType: model.DBTypeRedis, EnvironmentTag: "test", Password: "sensitive-password"}
	order := &model.CoreSqlOrder{SQL: "SET secret-key private-value EX 60", Type: 1, RequiresDBAApproval: true}
	if err := BindChange(order, src); err != nil {
		t.Fatal(err)
	}
	record := &api.Record{Table: "secret-key", AffectUnit: "key", Affected: 1, Plan: json.RawMessage(`"unfiltered-plan"`), Findings: []api.Finding{{RuleID: "rule.1", Status: "HIT", Evidence: json.RawMessage(`"private-evidence"`)}}}
	custom := []model.CoreCustomRule{{ID: 11, Pattern: "private-pattern", Level: "warning"}}
	assess := func() {
		t.Helper()
		if err := AssessChange(order, src, &api.AuditRole{MaxAffectRows: 37}, custom, []*api.Record{record}, []*api.Record{{RuleID: "custom.11", Level: 2}}); err != nil {
			t.Fatal(err)
		}
	}
	assess()
	if !order.TestExempt || order.RequiresDBAApproval || order.RiskLevel != 2 {
		t.Fatal(string(order.RiskSnapshot))
	}
	public, err := json.Marshal(order.ChangeReview)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"secret-key", "private-value", "private-evidence", "unfiltered-plan", "sensitive-password", "private-pattern", "MaxAffectRows", "max_affect_rows"} {
		if strings.Contains(string(public), v) {
			t.Fatalf("leaked %s", v)
		}
	}
	if !strings.Contains(string(public), "custom.11") || !strings.Contains(string(public), "rule.1") {
		t.Fatal(string(public))
	}
	src.IsProduction = true
	assess()
	if order.TestExempt || !order.RequiresDBAApproval {
		t.Fatal("production flag must override test tag")
	}
	src.IsProduction = false
	record.RequiresDBAApproval = true
	assess()
	if !order.RequiresDBAApproval || order.RiskLevel < 3 {
		t.Fatal("mandatory engine approval lost")
	}
}

func TestRiskObjectsAndBaseline(t *testing.T) {
	for _, tc := range []struct {
		kind        int
		sql, object string
	}{
		{0, "/* DROP TABLE fake */ DROP TABLE IF EXISTS `app`.`ledger`", "app.ledger"},
		{model.DBTypeMongoDB, `{"drop":"ledger"}`, "ledger"},
	} {
		src := &model.CoreDataSource{DBType: tc.kind, EnvironmentTag: "test"}
		o := &model.CoreSqlOrder{SQL: tc.sql}
		if err := BindChange(o, src); err != nil {
			t.Fatal(err)
		}
		if err := AssessChange(o, src, &api.AuditRole{}, nil, []*api.Record{{}}, nil); err != nil {
			t.Fatal(err)
		}
		if !o.TestExempt || !o.RequiresDBAApproval || o.RiskLevel != 4 || !strings.Contains(string(o.RiskSnapshot), tc.object) {
			t.Fatal(string(o.RiskSnapshot))
		}
	}
}
