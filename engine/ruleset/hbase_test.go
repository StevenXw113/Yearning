package ruleset

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"engine/api"
)

func TestHBaseCatalogRoundTrip(t *testing.T) {
	m, err := ManifestFor(DialectHBase)
	if err != nil || len(m.Rules) != 30 || m.Scope != ScopeDataSource {
		t.Fatal(m, err)
	}
	if _, err := ManifestFor("unknown"); err == nil {
		t.Fatal("unknown catalog")
	}
	d := Definition{Dialect: m.Dialect, Scope: m.Scope}
	typ := reflect.TypeOf(api.HBaseRules{})
	if typ.NumField() != len(m.Rules)+1 {
		t.Fatal("contract missing from manifest")
	}
	for _, r := range m.Rules {
		if r.ID != r.AuditRoleField || r.Effect == "" || r.Name == "" || r.Desc == "" || len(r.AllowedLevels) == 0 || len(r.Modes) == 0 {
			t.Fatal(r)
		}
		rule := Rule{ID: r.ID, Enabled: true, Level: r.DefaultLevel}
		switch r.ParamType {
		case ParamTypeInt:
			rule.Params, _ = json.Marshal(map[string]int{r.ParamKey: r.Max})
			if r.Min <= 0 || r.Max < r.Min || r.Unit == "" {
				t.Fatal(r)
			}
		case ParamTypeString:
			rule.Params, _ = json.Marshal(map[string]string{r.ParamKey: "demo"})
		case ParamTypeNone:
		default:
			t.Fatal(r)
		}
		d.Rules = append(d.Rules, rule)
	}
	role, err := Compile(d)
	if err != nil {
		t.Fatal(err)
	}
	fields := reflect.ValueOf(role.HBaseRules)
	for i := 0; i < typ.NumField(); i++ {
		if typ.Field(i).Name != "RuleLevels" && fields.Field(i).IsZero() {
			t.Error("missing runtime field", typ.Field(i).Name)
		}
	}
}

const hbRead = `{"dialect":"hbase","scope":"data_source","settings":{},"rules":[{"id":"HBaseMaxScanRows","enabled":true,"level":"warn","params":{"max_rows":10}},{"id":"HBaseAllowDropTable","enabled":false,"level":"error"}]}`

func TestHBaseCompile(t *testing.T) {
	def, role, err := decodeAndCompile([]byte(hbRead))
	if err != nil || role.MaxScanRows != 10 || role.AllowDropTable || role.HBaseRules.RuleLevels["HBaseMaxScanRows"] != "warn" || def.Rules[0].Level != LevelWarn {
		t.Fatalf("%+v %v", role, err)
	}
	for _, pair := range [][2]string{
		{`"hbase"`, `"mongodb"`},
		{`"data_source"`, `"global"`},
		{`"settings":{}`, `"settings":{"audit_unavailable":"allow"}`},
		{`"settings":{}`, `"extra":false`},
		{`"rules"`, `"Rules"`},
		{`"rules"`, `"rules":[],"rules"`},
		{`"enabled":true,`, ``},
		{`"enabled":true`, `"enabled":true,"reason":"removed"`},
		{`"enabled":true`, `"enabled":null`},
		{`"enabled":true`, `"enabled":false`},
		{`"enabled":false`, `"enabled":true`},
		{`"error"`, `"observe"`},
		{`"HBaseAllowDropTable"`, `"HBaseMaxScanRows"`},
		{`"HBaseAllowDropTable"`, `"unknown"`},
		{`"max_rows":10`, `"max_rows":10,"max_rows":11`},
		{`"max_rows":10`, `"max_rows":10,"other":1`},
		{`"max_rows":10`, `"max_rows":0`},
		{`"max_rows":10`, `"max_rows":101`},
		{`"max_rows":10`, `"max_rows":"10"`},
		{`"max_rows":10`, `"max_rows":null`},
		{`"max_rows":10`, ``},
		{`"max_rows":10`, `"foo":10`},
	} {
		input := strings.Replace(hbRead, pair[0], pair[1], 1)
		if _, _, err := decodeAndCompile([]byte(input)); err == nil {
			t.Errorf("accepted %s", input)
		}
	}
}

func TestHBaseInactiveParams(t *testing.T) {
	for _, list := range []string{"valid", "*", "demo,demo"} {
		input := strings.Replace(hbRead, `"HBaseAllowDropTable"`, `"HBaseAllowedTables","params":{"tables":"`+list+`"}`, 1)
		_, role, err := decodeAndCompile([]byte(input))
		if (err == nil) != (list == "valid") || err == nil && role.AllowedTables != "" {
			t.Errorf("disabled list %s %v", list, err)
		}
	}
}

func decodeAndCompile(data []byte) (Definition, *api.AuditRole, error) {
	d, err := DecodeStrict(data)
	if err != nil {
		return Definition{}, nil, err
	}
	role, err := Compile(d)
	return d, role, err
}

func TestHBaseEmptyDefinitionVsEmptyTemplate(t *testing.T) {
	d, err := DecodeStrict([]byte(`{"dialect":"hbase","scope":"data_source","rules":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Compile(d); err == nil {
		t.Error("empty HBase definition accepted")
	}
	for _, role := range []*api.AuditRole{nil, {}, {DmlWhere: true}} {
		got := mustFromRole(t, DialectHBase, role)
		if len(got.Rules) != 1 || !got.Enabled("HBaseMaxScanRows") || mustCompile(t, got).MaxScanRows != 100 {
			t.Fatalf("unsuitable default: %+v", got)
		}
	}
}
