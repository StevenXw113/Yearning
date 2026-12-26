package archguard

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"engine/api"
	"engine/internal/dorischeck"
	"engine/internal/mongocheck"
	"engine/internal/redischeck"
	"engine/ruleset"
)

// ManifestEditor consumes these rows directly; a missing label, switch or level
// is now a catalog error, not a missing entry in a second frontend registry.
func catalogRows(t *testing.T, dialect ruleset.Dialect) map[string]ruleset.ManifestRule {
	t.Helper()
	m, err := ruleset.ManifestFor(dialect)
	if err != nil || m.Dialect != dialect || m.Scope != ruleset.ScopeDataSource || len(m.Rules) == 0 {
		t.Fatalf("invalid %s catalog: %v", dialect, err)
	}
	rows := map[string]ruleset.ManifestRule{}
	for _, r := range m.Rules {
		if r.ID == "" || rows[r.ID].ID != "" || r.AuditRoleField == "" || strings.TrimSpace(r.Name) == "" || strings.TrimSpace(r.Desc) == "" || r.Category == "" || len(r.Modes) == 0 || !slices.Contains(r.AllowedLevels, string(r.DefaultLevel)) {
			t.Errorf("%s: incomplete or duplicate catalog row: %+v", dialect, r)
		}
		if dialect != ruleset.DialectMongoDB && r.ID != r.AuditRoleField {
			t.Errorf("%s: unexpected mapping %s -> %s", dialect, r.ID, r.AuditRoleField)
		}
		rows[r.ID] = r
	}
	return rows
}

func checkCatalogRule[M ~string](t *testing.T, row ruleset.ManifestRule, field, level string, modes []M) {
	t.Helper()
	if row.AuditRoleField != field || string(row.DefaultLevel) != level || !slices.EqualFunc(row.Modes, modes, func(a string, b M) bool { return a == string(b) }) {
		t.Errorf("expected %s (%s, %v), got %+v", field, level, modes, row)
	}
}

func TestCatalogMatchesRegisteredRules(t *testing.T) {
	mongo := catalogRows(t, ruleset.DialectMongoDB)
	for _, r := range mongocheck.All() {
		id := mongocheck.RuleID(r.Name())
		checkCatalogRule(t, mongo[id], r.Name(), string(r.DefaultLevel()), r.Modes())
		delete(mongo, id)
	}
	redis := catalogRows(t, ruleset.DialectRedis)
	for _, r := range redischeck.All() {
		checkCatalogRule(t, redis[r.Name()], r.Name(), string(r.DefaultLevel()), r.Modes())
		delete(redis, r.Name())
	}
	if len(mongo)+len(redis) != 0 {
		t.Errorf("catalog rows without implementation: mongo=%v redis=%v", mongo, redis)
	}
	doris := catalogRows(t, ruleset.DialectDoris)
	for _, r := range dorischeck.All() {
		checkCatalogRule(t, doris[r.Name()], r.Name(), string(r.DefaultLevel()), []string{"write"})
		delete(doris, r.Name())
	}
	mysql := catalogRows(t, ruleset.DialectMySQL)
	for _, r := range scanSelfRules(t) {
		if r.Group == selfRuleGroups[0] {
			for _, field := range r.Switches {
				if mysql[field].ID == "" || doris[field].ID == "" {
					t.Errorf("SQL switch %s missing from shared catalogs", field)
				}
			}
		}
	}
	for id, r := range doris {
		if !reflect.DeepEqual(mysql[id], r) {
			t.Errorf("Doris shared SQL rule %s differs from MySQL", id)
		}
	}
}

func TestCatalogNamespaceCoverage(t *testing.T) {
	for dialect, typ := range map[ruleset.Dialect]reflect.Type{
		ruleset.DialectMySQL:    reflect.TypeOf(api.AuditRole{}),
		ruleset.DialectHBase:    reflect.TypeOf(api.HBaseRules{}),
		ruleset.DialectPostgres: reflect.TypeOf(api.PostgresRules{}),
	} {
		rows := catalogRows(t, dialect)
		if dialect == ruleset.DialectPostgres {
			for _, def := range api.PostgresCatalog() {
				r := rows[def.ID]
				if r.Name != def.Name || r.Desc != def.Description || r.Category != def.Category || string(r.DefaultLevel) != def.DefaultLevel || r.ParamType != ruleset.ParamTypeNone {
					t.Errorf("stale PostgreSQL rule %s", def.ID)
				}
				delete(rows, def.ID)
			}
		}
		fields := map[string]string{}
		for id, r := range rows {
			fields[normSwitch(r.AuditRoleField)] = id
		}
		for i := 0; i < typ.NumField(); i++ {
			f := typ.Field(i)
			if f.Anonymous || f.Type.Kind() == reflect.Map || strings.HasPrefix(f.Name, "Doris") {
				continue
			}
			// Internal flags that have never been configurable audit rules.
			switch f.Name {
			case "PriRollBack", "DdlColumnsMustHaveIndex", "AllowCreateViewWithSelectStar":
				continue
			}
			key := normSwitch(strings.Split(f.Tag.Get("json"), ",")[0])
			id := fields[key]
			if id == "" {
				t.Errorf("no %s manifest entry for %s", dialect, f.Name)
			}
			delete(rows, id)
		}
		if len(rows) > 0 {
			t.Errorf("unbound %s catalog entries: %v", dialect, rows)
		}
	}
}

func TestEngineRegistryHasUsableCatalogs(t *testing.T) {
	for _, e := range api.Engines() {
		dialect := ruleset.Dialect(e.Kind)
		rows := catalogRows(t, dialect)
		d, err := ruleset.FromRole(dialect, &api.AuditRole{})
		if err != nil {
			t.Fatal(e.Kind, err)
		}
		if _, err := ruleset.Compile(d); err != nil {
			t.Fatal(e.Kind, err)
		}
		for id, r := range rows {
			if r.DefaultEnabled != d.Enabled(id) {
				t.Errorf("%s/%s: template and catalog disagree on default", e.Kind, id)
			}
			if dialect == ruleset.DialectHBase {
				lo, hi := api.HBaseRuleRange(id)
				if r.Min != lo || r.Max != hi || !slices.Equal(r.AllowedLevels, api.HBaseRuleLevels(id)) || !slices.Equal(r.Requires, api.HBaseRuleRequires(id)) {
					t.Errorf("%s: stale bounds, levels or dependencies", id)
				}
			}
			if dialect == ruleset.DialectPostgres && r.Effect == "setting" && !slices.Equal(r.AllowedLevels, []string{"warn"}) {
				t.Errorf("%s: configurable finding level on a standalone parameter", id)
			}
		}
	}
}
