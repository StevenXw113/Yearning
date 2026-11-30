package roles

import (
	"encoding/json"
	"strings"
	"testing"

	"Yearning-go/src/model"

	"engine/ruleset"
)

func TestRuleSetExportFromRule(t *testing.T) {
	mongoDefinition := ruleset.Definition{
		Dialect:  ruleset.DialectMongoDB,
		Dialects: []string{string(ruleset.DialectMongoDB)},
		Scope:    ruleset.ScopeDataSource,
		Rules: []ruleset.Rule{
			{ID: "mongo.multi_write", Enabled: true, Level: ruleset.LevelError},
			{ID: "mongo.collection.drop", Enabled: true, Level: ruleset.LevelError},
			{ID: "mongo.collection.rename", Enabled: true, Level: ruleset.LevelError},
			{ID: "mongo.account.privilege", Enabled: true, Level: ruleset.LevelError},
		},
	}
	definition, err := json.Marshal(mongoDefinition)
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name        string
		rule        *model.CoreRules
		wantDialect string
		wantDefn    bool
		wantCompat  []string
	}{
		{"mongo", &model.CoreRules{Definition: definition, Dialect: string(ruleset.DialectMongoDB), Scope: string(ruleset.ScopeDataSource)}, string(ruleset.DialectMongoDB), true, nil},
		{"sql", &model.CoreRules{AuditRole: model.JSON(`{"DDLForbidTruncate":true}`), Scope: string(ruleset.ScopeDataSource)}, "sql", false, []string{string(ruleset.DialectMySQL), string(ruleset.DialectPostgres)}},
		{"redis", &model.CoreRules{AuditRole: model.JSON(`{"RedisForbidDebug":true}`), Dialect: string(ruleset.DialectRedis), Scope: string(ruleset.ScopeDataSource)}, string(ruleset.DialectRedis), false, nil},
		{"doris", &model.CoreRules{AuditRole: model.JSON(`{"DorisRequireDistribution":true}`), Dialect: string(ruleset.DialectDoris), Scope: string(ruleset.ScopeDataSource)}, string(ruleset.DialectDoris), false, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			payload, err := ruleSetExportFromRule(tc.rule)
			if err != nil {
				t.Fatalf("ruleSetExportFromRule() error = %v", err)
			}
			if payload.Dialect != tc.wantDialect {
				t.Fatalf("dialect = %q, want %q", payload.Dialect, tc.wantDialect)
			}
			if (payload.Definition != nil) != tc.wantDefn {
				t.Fatalf("definition present = %v, want %v", payload.Definition != nil, tc.wantDefn)
			}
			if strings.Join(payload.CompatibleDialects, ",") != strings.Join(tc.wantCompat, ",") {
				t.Fatalf("compatible dialects = %v, want %v", payload.CompatibleDialects, tc.wantCompat)
			}
			encoded, err := json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(encoded), "export_version") || strings.Contains(string(encoded), "schema_version") {
				t.Fatalf("export contains version field: %s", encoded)
			}
		})
	}
}

func TestRuleSetExportRejectsNonMongoDefinition(t *testing.T) {
	rule := &model.CoreRules{
		Dialect:    string(ruleset.DialectMySQL),
		Definition: model.JSON(`{"dialect":"mysql"}`),
		Scope:      string(ruleset.ScopeDataSource),
	}
	if _, err := ruleSetExportFromRule(rule); err == nil || !strings.Contains(err.Error(), "仅 MongoDB") {
		t.Fatalf("ruleSetExportFromRule() error = %v, want non-Mongo definition rejection", err)
	}
}

func TestValidateImportDialect(t *testing.T) {
	for _, dialect := range []string{string(ruleset.DialectMySQL), string(ruleset.DialectPostgres), string(ruleset.DialectMongoDB), string(ruleset.DialectRedis), string(ruleset.DialectDoris)} {
		if err := validateImportDialect(dialect); err != nil {
			t.Fatalf("validateImportDialect(%q) error = %v", dialect, err)
		}
	}
	if err := validateImportDialect("sql"); err == nil {
		t.Fatal("validateImportDialect(sql) should require a concrete target dialect")
	}
}
