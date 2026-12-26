package ruleset

import (
	"encoding/json"
	"math"
	"reflect"
	"slices"
	"testing"

	"engine/api"
)

func mustCompile(t *testing.T, d Definition) *api.AuditRole {
	t.Helper()
	role, err := Compile(d)
	if err != nil {
		t.Fatal(err)
	}
	return role
}

func mustFromRole(t *testing.T, dialect Dialect, role *api.AuditRole) Definition {
	t.Helper()
	d, err := FromRole(dialect, role)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestRegisteredCatalogs(t *testing.T) {
	for dialect, count := range map[Dialect]int{DialectMySQL: 47, DialectRedis: 53, DialectDoris: 27, DialectPostgres: len(api.PostgresCatalog()) + 26, DialectHBase: 30, DialectMongoDB: 30} {
		t.Run(string(dialect), func(t *testing.T) {
			m, err := ManifestFor(dialect)
			if err != nil || m.Dialect != dialect || m.Scope != ScopeDataSource || len(m.Rules) != count {
				t.Fatalf("manifest: %v, got %d entries", err, len(m.Rules))
			}
			for _, role := range []*api.AuditRole{nil, {}} {
				d := mustFromRole(t, dialect, role)
				if d.Dialect != dialect || d.Scope != ScopeDataSource || d.Rules == nil {
					t.Fatalf("invalid initial definition: %+v", d)
				}
				data, err := json.Marshal(d)
				if err != nil {
					t.Fatal(err)
				}
				decoded, err := DecodeStrict(data)
				if err != nil {
					t.Fatal(err)
				}
				mustCompile(t, decoded)
			}
			m.Rules[0].AllowedLevels[0] = "bad"
			m.Rules[0].Modes[0] = "bad"
			fresh, _ := ManifestFor(dialect)
			if fresh.Rules[0].AllowedLevels[0] == "bad" || fresh.Rules[0].Modes[0] == "bad" {
				t.Fatal("shared mutable manifest")
			}
			d := Definition{Dialect: dialect, Scope: ScopeDataSource}
			for _, meta := range fresh.Rules {
				r := Rule{ID: meta.ID, Level: meta.DefaultLevel, Enabled: true}
				if !slices.Contains(meta.AllowedLevels, string(r.Level)) {
					t.Fatal(meta.ID)
				}
				switch meta.ParamType {
				case ParamTypeInt:
					if meta.Max < 1 || meta.Max < meta.Min {
						t.Fatal(meta.ID)
					}
					r.Params, _ = json.Marshal(map[string]int{meta.ParamKey: meta.Max})
				case ParamTypeString:
					v := "demo"
					switch meta.ID {
					case "RedisDbScope":
						v = "0-15"
					case "PostgresGovernanceJSON", "PostgresCapabilityJSON":
						v = "{}"
					case "PostgresProtectedObjects":
						v = "app.orders"
					case "PostgresSensitiveColumns":
						v = "app.users.phone"
					}
					r.Params, _ = json.Marshal(map[string]string{meta.ParamKey: v})
				case ParamTypeNone:
				default:
					t.Fatal(meta.ID)
				}
				d.Rules = append(d.Rules, r)
			}
			compiled := mustCompile(t, d)
			back := mustFromRole(t, dialect, compiled)
			if !reflect.DeepEqual(back.Rules, d.Rules) {
				t.Errorf("full catalog did not round trip: %d/%d", len(back.Rules), len(d.Rules))
			}
		})
	}
}

func TestSQLInversionSharedIDsAndLevels(t *testing.T) {
	for _, dialect := range []Dialect{DialectMySQL, DialectDoris} {
		d := mustFromRole(t, dialect, &api.AuditRole{DdlEnableDropDatabase: true, DmlWhere: true, MaxDdlAffectRows: 123, RuleLevels: map[string]string{"DDLEnableDropTable": "observe", "DMLWhere": "warn"}})
		if d.Enabled("DDLEnableDropDatabase") || !d.Enabled("DDLEnableDropTable") || !d.Enabled("MaxDDLAffectRows") {
			t.Fatal(d)
		}
		role := mustCompile(t, d)
		if role.DdlEnableDropTable || !role.DdlEnableDropDatabase || !role.DmlWhere || role.MaxDdlAffectRows != 123 || role.RuleLevels["DDLEnableDropTable"] != "observe" || role.RuleLevels["DMLWhere"] != "warn" {
			t.Fatal(role)
		}
	}
}

func TestPostgresSwitchAndParameterSemantics(t *testing.T) {
	cfg := api.PostgresRules{RuleEnabled: map[string]bool{"PostgresSelectStar": false}, RuleLevel: map[string]string{"PostgresSyntaxValidation": "observe"}, PostgresMaxResultRows: 125, PostgresRequireConcurrentIndex: true}
	d := mustFromRole(t, DialectPostgres, &api.AuditRole{PostgresRules: cfg})
	if d.Enabled("PostgresSelectStar") || !d.Enabled("PostgresSyntaxValidation") {
		t.Fatal("lost explicit false or missing default")
	}
	r, ok := d.Rule("PostgresMaxResultRows")
	if !ok || string(r.Params) != `{"value":125}` || r.Level != LevelWarn {
		t.Fatal(r)
	}
	role := mustCompile(t, d)
	if role.RuleEnabled["PostgresSelectStar"] || !role.RuleEnabled["PostgresSyntaxValidation"] || role.RuleLevel["PostgresSyntaxValidation"] != "observe" || len(role.RuleLevel) != 1 || !role.PostgresRequireConcurrentIndex || role.PostgresMaxResultRows != 125 || len(role.RuleLevels) > 0 {
		t.Fatal(role)
	}
	d.Rules = []Rule{{ID: "PostgresMaxAffectRows", Level: LevelWarn, Enabled: true, Params: json.RawMessage(`{"value":0}`)}}
	onlyParam := mustCompile(t, d)
	if onlyParam.RuleEnabled["PostgresSyntaxValidation"] || onlyParam.PostgresMaxAffectRows != 0 {
		t.Fatal("parameter must not enable findings")
	}
	if mustFromRole(t, DialectPostgres, onlyParam).Enabled("PostgresSyntaxValidation") {
		t.Fatal("omitted finding resurrected")
	}
}

func TestRedisNamespace(t *testing.T) {
	role := mustCompile(t, Definition{Dialect: DialectRedis, Scope: ScopeDataSource, Rules: []Rule{{ID: "RedisMaxKeyLen", Level: LevelObserve, Enabled: true, Params: json.RawMessage(`{"value":10}`)}}})
	if role.RedisMaxKeyLen != 10 || role.RedisRules.RuleLevels["RedisMaxKeyLen"] != "observe" || len(role.RuleLevels) > 0 {
		t.Fatal(role)
	}
}

func TestCompileRejectsInvalidInput(t *testing.T) {
	for _, tc := range []struct {
		dialect Dialect
		id      string
		level   Level
		params  string
	}{
		{DialectMySQL, "DMLWhere", LevelError, `{}`},
		{DialectMySQL, "DMLWhere", "fatal", ""},
		{DialectMySQL, "DMLMaxInsertRows", LevelError, `{"value":2147483648}`},
		{DialectRedis, "RedisMaxKeyLen", LevelWarn, `{"value":-2}`},
		{DialectRedis, "RedisMaxKeyLen", LevelWarn, `{"value":1,"value":2}`},
		{DialectRedis, "RedisDbScope", LevelError, `{"value":"15-2"}`},
		{DialectDoris, "DDLMaxKey", LevelError, `{"value":1}`},
		{DialectDoris, "DorisBucketLimit", LevelWarn, `{"other":1}`},
		{DialectPostgres, "PostgresMaxResultRows", LevelWarn, `{"value":1000001}`},
		{DialectPostgres, "PostgresMaxWorkMemKB", LevelWarn, `{"value":63}`},
		{DialectPostgres, "PostgresMaxPlanCost", LevelError, `{"value":1}`},
		{DialectPostgres, "PostgresGovernanceJSON", LevelWarn, `{"value":"{bad"}`},
		{DialectMongoDB, "mongo.index_name_spec", LevelWarn, `{"pattern":"["}`},
		{DialectMongoDB, "mongo.large_in_list", LevelWarn, `{"max_items":0}`},
	} {
		for _, enabled := range []bool{false, true} {
			d := Definition{Dialect: tc.dialect, Scope: ScopeDataSource, Rules: []Rule{{ID: tc.id, Level: tc.level, Enabled: enabled, Params: json.RawMessage(tc.params)}}}
			if role, err := Compile(d); err == nil || role != nil {
				t.Errorf("accepted %+v", tc)
			}
		}
	}
	for _, d := range []Definition{
		{Dialect: "global", Scope: ScopeDataSource},
		{Dialect: DialectMySQL, Scope: "global"},
		{Dialect: DialectMongoDB, Scope: ScopeDataSource, Settings: Settings{MaxAffectRows: math.MaxInt32 + 1}},
		{Dialect: DialectMySQL, Scope: ScopeDataSource, Settings: Settings{MaxAffectRows: 1}},
		{Dialect: DialectMySQL, Scope: ScopeDataSource, Rules: []Rule{{ID: "DMLWhere", Level: LevelWarn}, {ID: "DMLWhere", Level: LevelError}}},
	} {
		if _, err := Compile(d); err == nil {
			t.Fatalf("accepted %+v", d)
		}
	}
}

func TestMissingDropChecksFailClosed(t *testing.T) {
	for _, dialect := range []Dialect{DialectMySQL, DialectDoris} {
		d := Definition{Dialect: dialect, Scope: ScopeDataSource, Rules: []Rule{{ID: "DMLWhere", Enabled: true, Level: LevelError}}}
		role := mustCompile(t, d)
		if role.DdlEnableDropTable || role.DdlEnableDropDatabase {
			t.Fatalf("%s: omitted drop checks granted access", dialect)
		}
		for _, id := range []string{"DDLEnableDropTable", "DDLEnableDropDatabase"} {
			d.Rules = append(d.Rules, Rule{ID: id, Enabled: false, Level: LevelError})
			allowed := mustCompile(t, d)
			if !allowed.DdlEnableDropTable || allowed.DdlEnableDropDatabase != (id == "DDLEnableDropDatabase") {
				t.Fatalf("%s: wrong grant for %s", dialect, id)
			}
			back := mustFromRole(t, dialect, allowed)
			if r, ok := back.Rule(id); !ok || r.Enabled {
				t.Fatalf("%s: lost explicit false for %s", dialect, id)
			}
		}
	}
}

func TestStrictDefinitionShapeAndSettings(t *testing.T) {
	for _, raw := range []string{
		`{"dialect":"mysql","scope":"data_source"}`,
		`{"dialect":"mysql","dialects":["mysql"],"scope":"data_source","rules":[]}`,
		`{"dialect":"mongodb","scope":"data_source","rules":[],"settings":{"execution_timeout_ms":1}}`,
		`{"dialect":"mongodb","scope":"data_source","rules":[],"settings":{"max_result_bytes":1}}`,
		`{"dialect":"mongodb","scope":"data_source","rules":[],"settings":{"audit_unavailable":"block"}}`,
		`{"dialect":"mysql","scope":"data_source","rules":null}`,
		`{"dialect":"mysql","scope":"data_source","rules":{}}`,
		`{"dialect":"mysql","scope":"data_source","rules":[],"settings":{"max_affect_rows":0}}`,
		`{"dialect":"mongodb","scope":"data_source","rules":[],"settings":{"production_audit_required":false}}`,
		`{"dialect":"mongodb","scope":"data_source","rules":[],"settings":{"max_result_rows":0}}`,
		`{"dialect":"mongodb","scope":"data_source","rules":[],"settings":{"max_affect_rows":null}}`,
	} {
		if _, err := DecodeStrict([]byte(raw)); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
	d, err := DecodeStrict([]byte(`{"dialect":"mongodb","scope":"data_source","settings":{"max_affect_rows":2147483647},"rules":[]}`))
	if err != nil || d.Rules == nil || mustCompile(t, d).MongoMaxAffectRows != math.MaxInt32 {
		t.Fatal(d, err)
	}
	for _, s := range []Settings{{MaxAffectRows: -1}, {MaxAffectRows: math.MaxInt32 + 1}} {
		d.Settings = s
		if _, err := Compile(d); err == nil {
			t.Errorf("accepted %+v", s)
		}
	}
}

func TestSQLDeniedPermissionStillUsesConfiguredLevel(t *testing.T) {
	for _, dialect := range []Dialect{DialectMySQL, DialectDoris} {
		d := Definition{Dialect: dialect, Scope: ScopeDataSource, Rules: []Rule{{ID: "DMLAllowInsertNull", Enabled: false, Level: LevelWarn}}}
		role := mustCompile(t, d)
		if role.DmlAllowInsertNull || role.RuleLevels["DMLAllowInsertNull"] != "warn" {
			t.Errorf("%s lost active denial level", dialect)
		}
		back := mustFromRole(t, dialect, role)
		if r, ok := back.Rule("DMLAllowInsertNull"); !ok || r.Enabled || r.Level != LevelWarn {
			t.Errorf("%s: lost denial override", dialect)
		}
	}
}

func TestMongoDropAndRenameAreIndependent(t *testing.T) {
	d := Definition{Dialect: DialectMongoDB, Scope: ScopeDataSource, Rules: []Rule{
		{ID: "mongo.collection.drop", Enabled: true, Level: LevelWarn},
		{ID: "mongo.collection.rename", Enabled: true, Level: LevelError},
	}}
	role := mustCompile(t, d)
	if !role.MongoForbidDropCollection || !role.MongoForbidRenameCollection || role.MongoRules.RuleLevels["MongoForbidDropCollection"] != "warn" || role.MongoRules.RuleLevels["MongoForbidRenameCollection"] != "" {
		t.Fatal("levels collided")
	}
	d.Rules[0].Enabled = false
	role = mustCompile(t, d)
	if role.MongoForbidDropCollection || !role.MongoForbidRenameCollection {
		t.Fatal("switches collided")
	}
}

func TestPostgresQualifiedNames(t *testing.T) {
	for id, value := range map[string]string{"PostgresProtectedObjects": "app.orders,other.table", "PostgresSensitiveColumns": "app.orders.id\nother.table.id"} {
		r := Rule{ID: id, Enabled: true, Level: LevelWarn}
		d := Definition{Dialect: DialectPostgres, Scope: ScopeDataSource, Rules: []Rule{r}}
		for _, bad := range []string{"unqualified", "app.*", "app..column", ",,", "app.*.name"} {
			d.Rules[0].Params, _ = json.Marshal(map[string]string{"value": bad})
			if _, err := Compile(d); err == nil {
				t.Errorf("%s accepted %q", id, bad)
			}
		}
		d.Rules[0].Params, _ = json.Marshal(map[string]string{"value": value})
		mustCompile(t, d)
	}
}

func TestManifestOwnsSettingsAndRequiredSelection(t *testing.T) {
	for _, e := range api.Engines() {
		m, err := ManifestFor(Dialect(e.Kind))
		if err != nil || m.RequireEnabled != (m.Dialect == DialectHBase) {
			t.Fatalf("%s require_enabled: %v", e.Kind, err)
		}
		if m.Dialect != DialectMongoDB {
			if len(m.Settings) != 0 {
				t.Fatal("unexpected settings", e.Kind)
			}
			continue
		}
		want := SettingSpec{Key: "max_affect_rows", Name: "最大影响文档数", I18n: "MongoMaxAffectRows.name", Min: 0, Max: math.MaxInt32}
		if !slices.Equal(m.Settings, []SettingSpec{want}) {
			t.Fatal(m.Settings)
		}
		m.Settings[0].Max = 1
		fresh, _ := ManifestFor(m.Dialect)
		if fresh.Settings[0] != want {
			t.Fatal("mutable setting metadata")
		}
	}
}

func TestMongoLevelsNeverFallBackToSQL(t *testing.T) {
	role := &api.AuditRole{MongoRules: api.MongoRules{MongoForbidMultiWrite: true}, RuleLevels: map[string]string{"MongoForbidMultiWrite": "observe"}}
	d := mustFromRole(t, DialectMongoDB, role)
	if d.LevelOf("mongo.multi_write", "") != LevelError {
		t.Error("top-level severity leaked into Mongo")
	}
	role.MongoRules.RuleLevels = map[string]string{"MongoForbidMultiWrite": "warn"}
	d = mustFromRole(t, DialectMongoDB, role)
	if d.LevelOf("mongo.multi_write", "") != LevelWarn || mustCompile(t, d).RuleLevels != nil {
		t.Error("Mongo severity outside namespace")
	}
}
