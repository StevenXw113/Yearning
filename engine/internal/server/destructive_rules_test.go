package server

import (
	"engine/api"
	"engine/internal/postgrescheck"
	"engine/internal/sqltext"
	"testing"
)

func TestDestructiveRuleLevels(t *testing.T) {
	for _, tc := range []struct {
		level string
		want  uint32
	}{{"error", 1}, {"warn", 2}, {"observe", 3}} {
		t.Run(tc.level, func(t *testing.T) {
			for id, text := range map[string]string{"DDLEnableDropTable": "DROP TABLE orders", "DDLEnableDropDatabase": "DROP SCHEMA app", "DDLForbidTruncate": "TRUNCATE TABLE orders"} {
				role := &api.AuditRole{DdlForbidTruncate: true, RuleLevels: map[string]string{id: tc.level}}
				rec, tokens := auditSQLStatement(t.Context(), sqltext.MySQL, text, "app", role, reviewPlan{})
				if rec.RuleID != id || rec.Level != tc.want {
					t.Fatalf("MySQL %s: %+v", id, rec)
				}
				doris := &api.Record{Sql: text}
				checkDorisSharedPolicies(doris, role, tokens, reviewPlan{})
				if doris.RuleID != id || doris.Level != tc.want {
					t.Fatalf("Doris %s: %+v", id, doris)
				}
			}
			const id = "PostgresDestructiveDDL"
			pg := &api.Record{}
			cfg := api.PostgresRules{RuleEnabled: map[string]bool{id: true}, RuleLevel: map[string]string{id: tc.level}}
			addConfiguredPostgresFinding(pg, cfg, postgrescheck.Finding(id, "table", "HIT", "DENY", "", "drop table"))
			if pg.Level != tc.want {
				t.Fatalf("PostgreSQL: %+v", pg)
			}
			cfg.RuleEnabled[id] = false
			disabled := &api.Record{}
			addConfiguredPostgresFinding(disabled, cfg, postgrescheck.Finding(id, "table", "HIT", "DENY", "", "drop table"))
			if disabled.Level != 0 {
				t.Fatal("disabled PostgreSQL rule blocked")
			}
			for _, req := range []*api.CheckRequest{
				{Source: &api.DataSource{Kind: "mongodb"}, Mode: "write", Schema: "app", Sql: `{"drop":"orders"}`, RuleSet: &api.AuditRole{MongoRules: api.MongoRules{MongoForbidDropCollection: true, RuleLevels: map[string]string{"MongoForbidDropCollection": tc.level}}}},
				{Source: &api.DataSource{Kind: "redis"}, Mode: "write", Schema: "db0", Sql: "RENAME app:a app:b", RuleSet: &api.AuditRole{RedisRules: api.RedisRules{RedisForbidRename: true, RuleLevels: map[string]string{"RedisForbidRename": tc.level}}}},
			} {
				reply, err := NewEngine().Check(t.Context(), req)
				if err != nil || !reply.Ok || len(reply.Records) != 1 || reply.Records[0].Level != tc.want {
					t.Fatalf("%s: %+v err=%v", req.Source.Kind, reply, err)
				}
			}
		})
	}
}
