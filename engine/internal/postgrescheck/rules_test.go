package postgrescheck

import (
	"engine/api"
	"engine/internal/sqltext"
	"testing"
)

func TestPostgresCatalogAndStaticRules(t *testing.T) {
	seen := map[string]bool{}
	for _, r := range Catalog() {
		if seen[r.ID] || r.Condition == "" || r.Evidence == "" || r.Name == "" || r.Description == "" {
			t.Fatalf("invalid rule %s", r.ID)
		}
		seen[r.ID] = true
	}
	if len(seen) != 84 {
		t.Fatalf("catalog has %d rules", len(seen))
	}
	cases := []struct{ sql, id string }{
		{"COPY app.t TO PROGRAM 'id'", "PostgresExternalAccess"}, {"ALTER TABLE app.t OWNER TO other", "PostgresSecurityPolicyChange"}, {"SET ROLE postgres", "PostgresSessionParameterChange"}, {"CREATE ROLE x", "PostgresAdministrativeCommand"}, {"DO $$BEGIN NULL; END$$", "PostgresDynamicStatement"}, {"SELECT nextval('s')", "PostgresReadOnlySemantics"}, {"ALTER ROLE x PASSWORD 'hidden'", "PostgresCredentialExposure"},
		{"DROP TABLE app.t CASCADE", "PostgresCascadeDDL"}, {"ALTER TABLE app.t ALTER COLUMN v TYPE text", "PostgresColumnDataLoss"}, {"ALTER TABLE app.t ALTER COLUMN v SET DEFAULT 1", "PostgresDefaultValueChange"}, {"ALTER TABLE app.t ADD COLUMN v integer DEFAULT 1", "PostgresAddedColumnRewrite"}, {"ALTER TABLE app.t ATTACH PARTITION app.c FOR VALUES FROM (1) TO (10)", "PostgresPartitionChange"}, {"CREATE INDEX idx ON app.t(v) INCLUDE(note)", "PostgresIndexChange"}, {"ALTER TABLE app.t DISABLE TRIGGER ALL", "PostgresIntegrityProtection"}, {"CREATE UNLOGGED TABLE app.t(id integer)", "PostgresStorageChange"}, {"CREATE TABLE app.t AS SELECT * FROM app.s", "PostgresDDLReadCost"}, {"VACUUM FULL app.t", "PostgresMaintenanceOperation"},
		{"UPDATE app.t SET v=2 WHERE TRUE", "PostgresWritePredicate"}, {"UPDATE app.t SET v=s.v FROM app.s s WHERE id=1", "PostgresUpdateSourceUniqueness"}, {"INSERT INTO app.t(id) VALUES(1) ON CONFLICT(id) DO NOTHING", "PostgresConflictWrite"}, {"INSERT INTO app.t VALUES(1)", "PostgresInsertColumnList"}, {"UPDATE app.t SET v=v WHERE id=1", "PostgresRedundantUpdate"}, {"DELETE FROM app.t WHERE id=1 RETURNING *", "PostgresReturningOutput"}, {"UPDATE app.t SET v=2 WHERE ctid='(0,1)'", "PostgresPersistentCTID"}, {"INSERT INTO app.t(id) VALUES(nextval('s'))", "PostgresSequenceSideEffect"}, {"WITH x AS (DELETE FROM app.t WHERE id=1 RETURNING id) UPDATE app.t SET v=2 WHERE id=1", "PostgresRepeatedRowWrite"},
		{"SELECT * FROM app.t", "PostgresSelectStar"}, {"SELECT id FROM app.t FOR SHARE", "PostgresRowLockQuery"}, {"SELECT generate_series(1,1000)", "PostgresRecursiveExpansion"}, {"SELECT id FROM app.t WHERE id=$1", "PostgresParameterPlan"}, {"WITH x AS MATERIALIZED (SELECT id FROM app.t) SELECT * FROM x", "PostgresOptimizationBarrier"}, {"COMMIT", "PostgresTransactionBoundary"},
	}
	for _, tc := range cases {
		t.Run(tc.id, func(t *testing.T) {
			tokens, err := sqltext.Scan(tc.sql, sqltext.Options{Dialect: sqltext.Postgres})
			if err != nil {
				t.Fatal(err)
			}
			p := Review(tokens, api.PostgresRules{RuleEnabled: map[string]bool{tc.id: true}}, tokens[0].Is("SELECT"))
			found := false
			for _, f := range p.Findings {
				if f.RuleID == tc.id && f.Status == "HIT" {
					found = true
				}
			}
			if !found {
				t.Fatalf("missing %s: %+v", tc.id, p.Findings)
			}
		})
	}
}

func TestPostgresPlanMetricsAndStructure(t *testing.T) {
	raw := []byte(`[{"Plan":{"Node Type":"Limit","Plan Rows":1,"Plan Width":16,"Total Cost":100,"Plans":[{"Node Type":"Sort","Plan Rows":100000,"Plan Width":100,"Total Cost":99,"Plans":[{"Node Type":"Seq Scan","Plan Rows":100000,"Plan Width":100,"Total Cost":98,"Filter":"lower(note) = 'x'"}]}]}}]`)
	p, err := ParsePlan(raw)
	if err != nil {
		t.Fatal(err)
	}
	if p.MaxNodeRows != 100000 || p.OutputRows != 1 || p.TotalCost != 100 {
		t.Fatalf("incorrect plan metrics %+v", p)
	}
	hits := map[string]bool{}
	for _, f := range p.Findings(api.PostgresRules{RuleEnabled: map[string]bool{"PostgresScanCost": true, "PostgresIndexPredicate": true, "PostgresIntermediateResult": true, "PostgresUpstreamCost": true}, PostgresMaxPlanRows: 1000, PostgresMaxPlanCost: 10, PostgresMaxIntermediateBytes: 1000}) {
		if f.Status == "HIT" {
			hits[f.RuleID] = true
		}
		if !f.Estimated {
			t.Fatalf("unmarked estimate %+v", f)
		}
	}
	for _, id := range []string{"PostgresScanCost", "PostgresIndexPredicate", "PostgresIntermediateResult", "PostgresUpstreamCost"} {
		if !hits[id] {
			t.Fatalf("missing hit %s", id)
		}
	}
}

func TestPostgresPolicyMatchesCommonLevels(t *testing.T) {
	configured := ApplyPolicy([]api.Finding{Finding("PostgresScanCost", "query", "HIT", "WARN", "", "cost")}, api.PostgresRules{RuleEnabled: map[string]bool{"PostgresScanCost": true}, RuleLevel: map[string]string{"PostgresScanCost": "error"}})
	if configured[0].Level != "error" || configured[0].Action != "DENY" {
		t.Fatalf("configured catalog level ignored: %+v", configured)
	}
	for _, tc := range []struct{ level, action string }{{"error", "DENY"}, {"warn", "WARN"}, {"observe", "OBSERVE"}} {
		cfg := api.PostgresRules{RuleEnabled: map[string]bool{"PostgresSelectStar": true}, RuleLevel: map[string]string{"PostgresSelectStar": tc.level}}
		tokens, _ := sqltext.Scan("SELECT * FROM app.t", sqltext.Options{Dialect: sqltext.Postgres})
		p := Review(tokens, cfg, true)
		found := false
		for _, f := range p.Findings {
			if f.RuleID == "PostgresSelectStar" && f.Status == "HIT" {
				found = true
				if f.Action != tc.action || f.Level != tc.level {
					t.Fatalf("policy did not affect backend: %+v", f)
				}
			}
		}
		if !found {
			t.Fatal("missing query rule")
		}
	}
	cfg := api.PostgresRules{RuleEnabled: map[string]bool{"PostgresSelectStar": false, "PostgresObjectPermission": false}, RuleLevel: map[string]string{"PostgresObjectPermission": "observe"}}
	fs := ApplyPolicy([]api.Finding{Finding("PostgresSelectStar", "query", "HIT", "WARN", "", "star"), Finding("PostgresObjectPermission", "security", "HIT", "DENY", "", "permission")}, cfg)
	if fs[0].Reason != "RULE_DISABLED" || fs[1].Reason != "RULE_DISABLED" {
		t.Fatalf("policy boundary incorrect %+v", fs)
	}
	p, err := ParsePlan([]byte(`[{"Plan":{"Node Type":"Seq Scan","Plan Rows":1,"Plan Width":4,"Total Cost":1}}]`))
	if err != nil {
		t.Fatal(err)
	}
	seen := false
	for _, f := range p.Findings(api.PostgresRules{RuleEnabled: map[string]bool{"PostgresScanCost": true}, PostgresMaxPlanCost: 100}) {
		if f.RuleID == "PostgresScanCost" && f.Status == "PASS" {
			seen = true
		}
	}
	if !seen {
		t.Fatal("under-budget scan lost evaluated PASS")
	}
}
