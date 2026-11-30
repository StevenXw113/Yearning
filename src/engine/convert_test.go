package engine

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"engine/api"
)

func TestRecordFromAPIPreservesRecordFields(t *testing.T) {
	for _, tc := range []struct {
		name   string
		record *api.Record
	}{
		{
			name: "Redis estimated keys",
			record: &api.Record{Sql: "MSET a 1 b 2", Affected: 2, AffectedKnown: false,
				AffectUnit: "key", Level: 3},
		},
		{
			name:   "Redis zero estimate",
			record: &api.Record{Sql: "PING", AffectUnit: "key", Level: 3},
		},
		{
			name: "64 bit affected count",
			record: &api.Record{Affected: 1<<32 + 2, AffectedKnown: true,
				AffectUnit: "key", ExecutionState: "succeeded"},
		},
		{
			name: "unknown execution stays unknown",
			record: &api.Record{Affected: 2, AffectedKnown: false,
				AffectUnit: "key", ExecutionState: "unknown"},
		},
		{
			name: "legacy MySQL fields",
			record: &api.Record{Sql: "UPDATE items SET price=2 WHERE id=1", AffectRows: 7,
				Status: "ok", Error: "warning", Level: 2, ExecTime: "0.01", Table: "items",
				Schema: "inventory", IsOsc: true, InsulateWordList: []string{"price"}, Rollback: "rollback"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gotJSON, err := json.Marshal(RecordFromAPI(tc.record))
			if err != nil {
				t.Fatal(err)
			}
			wantJSON, err := json.Marshal(tc.record)
			if err != nil {
				t.Fatal(err)
			}
			var got, want map[string]json.RawMessage
			if err := json.Unmarshal(gotJSON, &got); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(wantJSON, &want); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("converted JSON = %s, want %s", gotJSON, wantJSON)
			}
		})
	}
	if got := RecordFromAPI(nil); !reflect.DeepEqual(got, Record{}) {
		t.Errorf("nil record = %+v, want zero record", got)
	}
}

// Every persisted self-rule leaf must reach the wire with the same value.
func TestAuditRoleSelfRuleFieldsAreMapped(t *testing.T) {
	src := &AuditRole{}
	fillRuleLeaves(reflect.ValueOf(src).Elem())
	src.MongoRules.RuleLevel = map[string]string{"MongoForbidWhere": "observe"}
	src.RedisRules.RuleLevel = map[string]string{"RedisForbidDangerous": "warn"}
	src.RuleLevel = map[string]string{"DMLWhere": "error"}
	got := AuditRoleToAPI(src)
	if got == nil {
		t.Fatal("AuditRoleToAPI returned nil")
	}
	wantLeaves := ruleLeaves(reflect.ValueOf(src).Elem())
	gotLeaves := ruleLeaves(reflect.ValueOf(got).Elem())
	if len(wantLeaves) < 70 || len(gotLeaves) != len(wantLeaves) {
		t.Fatalf("incomplete field coverage: source=%d wire=%d", len(wantLeaves), len(gotLeaves))
	}
	for key, want := range wantLeaves {
		if value, ok := gotLeaves[key]; !ok || value != want {
			t.Errorf("%s = %v, want %v", key, value, want)
		}
	}
	if !reflect.DeepEqual(got.MongoRules.RuleLevels, src.MongoRules.RuleLevel) || !reflect.DeepEqual(got.RedisRules.RuleLevels, src.RedisRules.RuleLevel) || !reflect.DeepEqual(got.RuleLevels, src.RuleLevel) {
		t.Fatalf("engine levels crossed namespaces: %+v", got)
	}
}

func fillRuleLeaves(v reflect.Value) {
	for i := 0; i < v.NumField(); i++ {
		f := v.Type().Field(i)
		if f.Anonymous && f.Type.Kind() == reflect.Struct {
			fillRuleLeaves(v.Field(i))
			continue
		}
		if !isSelfRuleField(f.Name) {
			continue
		}
		switch f.Type.Kind() {
		case reflect.Bool:
			v.Field(i).SetBool(true)
		case reflect.Int:
			v.Field(i).SetInt(int64(i + 7))
		case reflect.String:
			v.Field(i).SetString(f.Name)
		}
	}
}

func ruleLeaves(v reflect.Value) map[string]any {
	out := map[string]any{}
	for i := 0; i < v.NumField(); i++ {
		f := v.Type().Field(i)
		if f.Anonymous && f.Type.Kind() == reflect.Struct {
			for k, value := range ruleLeaves(v.Field(i)) {
				out[f.Tag.Get("json")+"."+k] = value
			}
			continue
		}
		if !isSelfRuleField(f.Name) {
			continue
		}
		name := strings.ToLower(strings.ReplaceAll(f.Tag.Get("json"), "_", ""))
		switch v.Field(i).Kind() {
		case reflect.Int, reflect.Int32:
			out[name] = v.Field(i).Int()
		default:
			out[name] = v.Field(i).Interface()
		}
	}
	return out
}

func isSelfRuleField(name string) bool {
	return strings.HasPrefix(name, "Mongo") || strings.HasPrefix(name, "Redis") || strings.HasPrefix(name, "Doris")
}

func TestAuditRoleToAPINamespacedRules(t *testing.T) {
	var role AuditRole
	if err := json.Unmarshal([]byte(`{"DMLWhere":true,"DMLMaxInsertRows":19,"MaxAffectRows":25,"RuleLevel":{"DMLWhere":"warn"},"mongodb":{"MongoForbidEmptyFilter":true,"MongoMaxAffectRows":17,"MongoForbidImmutableId":true,"RuleLevel":{"MongoForbidEmptyFilter":"observe"}},"redis":{"RedisRequireTtl":true,"RedisMinTtl":60,"RuleLevel":{"RedisRequireTtl":"error"}}}`), &role); err != nil {
		t.Fatal(err)
	}
	got := AuditRoleToAPI(&role)
	if !got.DmlWhere || got.DmlMaxInsertRows != 19 || got.MaxAffectRows != 25 || got.RuleLevels["DMLWhere"] != "warn" {
		t.Fatalf("MySQL mapping changed: %+v", got)
	}
	if !got.MongoForbidEmptyFilter || !got.MongoForbidImmutableId || got.MongoMaxAffectRows != 17 || got.MongoRules.RuleLevels["MongoForbidEmptyFilter"] != "observe" {
		t.Fatalf("Mongo mapping lost values: %+v", got.MongoRules)
	}
	if !got.RedisRequireTtl || got.RedisMinTtl != 60 || got.RedisRules.RuleLevels["RedisRequireTtl"] != "error" {
		t.Fatalf("Redis mapping lost values: %+v", got.RedisRules)
	}
	if AuditRoleToAPI(nil) != nil {
		t.Fatal("nil rules must stay nil")
	}
}

func TestAuditRoleFromAPI(t *testing.T) {
	in := &api.AuditRole{
		MongoRules: api.MongoRules{
			MongoForbidMultiWrite:   true,
			MongoForbidAdminCommand: true,
			MongoLargeInList:        10,
			MongoMaxAffectRows:      20,
		},
	}
	got := AuditRoleFromAPI(in)
	if got == nil {
		t.Fatal("AuditRoleFromAPI() = nil")
	}
	if !got.MongoForbidMultiWrite || !got.MongoForbidAdminCommand {
		t.Fatalf("Mongo 规则映射丢失: %#v", got)
	}
	if got.MongoLargeInList != 10 || got.MongoMaxAffectRows != 20 {
		t.Fatalf("Mongo 参数映射错误: large=%d affect=%d", got.MongoLargeInList, got.MongoMaxAffectRows)
	}
	if AuditRoleFromAPI(nil) != nil {
		t.Fatal("nil 输入应返回 nil")
	}
}
