package roles

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"Yearning-go/src/engine"
	"Yearning-go/src/model"

	"engine/ruleset"
)

func TestNormalizeMongoRuleSetFromDefinition(t *testing.T) {
	def := ruleset.Definition{
		Dialect:  ruleset.DialectMongoDB,
		Scope:    ruleset.ScopeDataSource,
		Settings: ruleset.Settings{MaxAffectRows: 100},
		Rules: []ruleset.Rule{
			{ID: "mongo.multi_write", Enabled: true, Level: ruleset.LevelError},
			{ID: "mongo.large_in_list", Enabled: true, Level: ruleset.LevelWarn, Params: json.RawMessage(`{"max_items":50}`)},
		},
	}
	data, err := json.Marshal(def)
	if err != nil {
		t.Fatal(err)
	}
	rule := &model.CoreRules{Definition: data}
	if err := normalizeMongoRuleSet(rule); err != nil {
		t.Fatalf("normalizeMongoRuleSet() error = %v", err)
	}
	var old engine.AuditRole
	if err := rule.AuditRole.UnmarshalToJSON(&old); err != nil {
		t.Fatalf("Definition 转换出的 AuditRole 非法: %v", err)
	}
	if !old.MongoForbidMultiWrite || old.MongoLargeInList != 50 || old.MongoMaxAffectRows != 100 {
		t.Fatalf("Definition -> AuditRole 转换错误: %#v", old)
	}
	if rule.Dialect != string(ruleset.DialectMongoDB) || rule.Scope != string(ruleset.ScopeDataSource) {
		t.Fatalf("规则集元数据错误: dialect=%q scope=%q", rule.Dialect, rule.Scope)
	}
}

func TestNormalizeMongoRuleSetRequiresDefinition(t *testing.T) {
	rule := &model.CoreRules{Dialect: string(ruleset.DialectMongoDB), AuditRole: model.JSON(`{"MongoForbidMultiWrite":true}`)}
	if err := normalizeMongoRuleSet(rule); err == nil || !strings.Contains(err.Error(), "不能为空") {
		t.Fatalf("expected empty-definition rejection, got %v", err)
	}
}

func TestNormalizeMongoRuleSetRejectsNonMongoDefinition(t *testing.T) {
	rule := &model.CoreRules{Dialect: string(ruleset.DialectMySQL), Definition: model.JSON(`{"dialect":"mysql"}`)}
	if err := normalizeMongoRuleSet(rule); err == nil || !strings.Contains(err.Error(), "仅 MongoDB") {
		t.Fatalf("expected non-Mongo definition rejection, got %v", err)
	}
}

func TestDecodeRuleSetHistorySnapshotRoundTrip(t *testing.T) {
	rule := &model.CoreRules{
		ID:        42,
		Desc:      "imported",
		AuditRole: model.JSON(`{"MongoForbidMultiWrite":true}`),
		Definition: model.JSON(`{
			"dialect": "mongodb",
			"scope": "data_source",
			"settings": {"max_affect_rows": 100},
			"rules": [
				{"id":"mongo.multi_write","enabled":true,"level":"error"},
				{"id":"mongo.future_rule","enabled":false,"level":"warn","reason":"future"}
			]
		}`),
		Dialect: string(ruleset.DialectMongoDB),
		Scope:   string(ruleset.ScopeDataSource),
	}
	raw, err := json.Marshal(rule)
	if err != nil {
		t.Fatalf("marshal CoreRules failed: %v", err)
	}
	decoded, err := decodeRuleSetHistorySnapshot(raw)
	if err != nil {
		t.Fatalf("decodeRuleSetHistorySnapshot() error = %v", err)
	}
	restored, err := restoreRuleSetFromHistory(decoded)
	if err != nil {
		t.Fatalf("restoreRuleSetFromHistory() error = %v", err)
	}
	if restored.Desc != rule.Desc || restored.Dialect != rule.Dialect || restored.Scope != rule.Scope {
		t.Fatalf("snapshot metadata lost: %#v", restored)
	}
	compactJSON := func(data model.JSON) string {
		var out bytes.Buffer
		if err := json.Compact(&out, data); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	if compactJSON(restored.AuditRole) != compactJSON(rule.AuditRole) || compactJSON(restored.Definition) != compactJSON(rule.Definition) {
		t.Fatalf("snapshot body changed:\naudit=%s\ndefinition=%s", restored.AuditRole, restored.Definition)
	}
	def, err := ruleset.Decode(restored.Definition)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := def.Rule("mongo.future_rule"); !ok {
		t.Fatalf("future rule lost on rollback: %#v", def.Rules)
	}
}

func TestDecodeRuleSetHistorySnapshotRejectsCreationBeforeState(t *testing.T) {
	// 新增规则集时 before 为 nil，序列化成 null，回滚必须被拒绝。
	raw, err := json.Marshal((*model.CoreRules)(nil))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decodeRuleSetHistorySnapshot(raw); err == nil || !strings.Contains(err.Error(), "无法回滚") {
		t.Fatalf("decodeRuleSetHistorySnapshot() error = %v, want empty snapshot rollback rejection", err)
	}
}

func TestNormalizeMongoRuleSetPreservesDisabledRules(t *testing.T) {
	def := ruleset.Definition{
		Dialect:  ruleset.DialectMongoDB,
		Dialects: []string{string(ruleset.DialectMongoDB)},
		Scope:    ruleset.ScopeDataSource,
		Rules: []ruleset.Rule{
			{ID: "mongo.multi_write", Enabled: true, Level: ruleset.LevelError},
			{ID: "mongo.collection.drop", Enabled: false, Level: ruleset.LevelError},
		},
	}
	data, err := json.Marshal(def)
	if err != nil {
		t.Fatal(err)
	}
	rule := &model.CoreRules{Definition: data}
	if err := normalizeMongoRuleSet(rule); err != nil {
		t.Fatalf("normalizeMongoRuleSet() error = %v", err)
	}
	out, err := ruleset.Decode(rule.Definition)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"mongo.collection.drop", "mongo.collection.rename", "mongo.account.privilege"} {
		if out.Enabled(id) {
			t.Fatalf("disabled rule %s was enabled: %#v", id, out.Rules)
		}
	}
}

func TestHBasePolicyHistoryAndExport(t *testing.T) {
	rule := &model.CoreRules{Dialect: "hbase", Scope: "data_source", AuditRole: model.JSON(`{"hbase":{"HBaseForceMask":true,"HBaseRequireLimit":true,"RuleLevel":{"HBaseRequireLimit":"warn"}}}`)}
	data, err := json.Marshal(rule)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := restoreRuleSetFromHistory(data)
	if err != nil || len(restored.Definition) > 0 {
		t.Fatal(err)
	}
	exported, err := ruleSetExportFromRule(restored)
	if err != nil || exported.Dialect != "hbase" || !bytes.Equal(exported.AuditRole, rule.AuditRole) || validateImportDialect(exported.Dialect) != nil {
		t.Fatalf("policy lost: %+v %v", exported, err)
	}
	if _, err := restoreRuleSetFromHistory([]byte(`{"dialect":"hbase","audit_role":{"hbase":{"RuleLevel":{"HBaseRequireLimit":"warn"}}}}`)); err == nil {
		t.Fatal("level alone must not replace an active policy")
	}
	if _, err := restoreRuleSetFromHistory([]byte(`{"dialect":"hbase","audit_role":{"hbase":{"HBaseMaxScanRows":101}}}`)); err == nil {
		t.Fatal("invalid history restored")
	}
}
