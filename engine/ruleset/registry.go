package ruleset

import (
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"

	"engine/api"
)

var (
	queryMode = []string{"query"}
	bothModes = []string{"write", "query"}
)

type entry struct {
	id, category, name, desc       string
	level                          Level
	param                          ParamType
	max                            int
	modes                          []string
	shared, inverted, fixed, allow bool
}

func entriesManifest(dialect Dialect, entries []entry) Manifest {
	m := Manifest{Dialect: dialect, Scope: ScopeDataSource}
	if dialect == DialectPostgres {
		for _, r := range api.PostgresCatalog() {
			m.Rules = append(m.Rules, ManifestRule{
				ID: r.ID, AuditRoleField: r.ID, Name: r.Name, Desc: r.Description,
				Category: r.Category, Modes: bothModes, ParamType: ParamTypeNone,
				DefaultLevel: Level(r.DefaultLevel), DefaultEnabled: true, Effect: "finding",
			})
		}
	}
	for _, e := range entries {
		if dialect == DialectDoris && !e.shared && !strings.HasPrefix(e.id, "Doris") {
			continue
		}
		r := ManifestRule{
			ID: e.id, AuditRoleField: e.id, Name: e.name, Desc: e.desc, Category: e.category,
			Inverted: e.inverted, DefaultEnabled: e.inverted, DefaultLevel: e.level,
			ParamType: e.param, Modes: e.modes, Max: e.max,
		}
		if r.DefaultLevel == "" {
			r.DefaultLevel = LevelError
		}
		if r.Modes == nil {
			r.Modes = []string{"write"}
		}
		if r.ParamType == "" {
			r.ParamType = ParamTypeNone
		} else {
			r.ParamKey = "value"
		}
		if e.allow {
			r.Effect = "allow"
		}
		if e.fixed || dialect == DialectPostgres {
			r.AllowedLevels = []string{string(r.DefaultLevel)}
			r.Effect = "setting"
		}
		if dialect == DialectPostgres {
			r.Modes = bothModes
			if r.ParamType == ParamTypeInt && r.Max == 0 {
				r.Max = 9007199254740991
			}
		}
		m.Rules = append(m.Rules, r)
	}
	return m
}

// Only registered IDs have a binding. Resolve Go's acronym spelling once at
// registration, never by looking up a field supplied by a caller.
type catalog struct {
	manifest Manifest
	ids      map[string]struct{}
	fields   [][]int
}

func register(m Manifest) catalog {
	c := catalog{manifest: m, ids: make(map[string]struct{}, len(m.Rules)), fields: make([][]int, len(m.Rules))}
	for i := range m.Rules {
		r := &m.Rules[i]
		if _, ok := c.ids[r.ID]; ok {
			panic("duplicate rule: " + r.ID)
		}
		c.ids[r.ID] = struct{}{}
		if len(r.AllowedLevels) == 0 {
			r.AllowedLevels = []string{"error", "warn", "observe"}
		}
		if r.Effect == "finding" {
			continue
		}
		name := strings.TrimPrefix(r.AuditRoleField, "HBase")
		field, ok := reflect.TypeFor[api.AuditRole]().FieldByNameFunc(func(n string) bool { return strings.EqualFold(n, name) })
		if !ok {
			panic("missing AuditRole field: " + r.ID)
		}
		c.fields[i] = field.Index
		if r.ParamType == ParamTypeInt && r.Max == 0 {
			r.Min, r.Max = 1, math.MaxInt32
			// The SQL planner narrows these two uint32 fields to int32.
			if field.Type.Kind() == reflect.Uint32 && r.ID != "DDLMaxKeyParts" && r.ID != "DDLMaxCharLength" {
				r.Max = math.MaxUint32
			}
		}
	}
	return c
}

var catalogs = map[Dialect]catalog{
	DialectMySQL:    register(entriesManifest(DialectMySQL, sqlEntries)),
	DialectDoris:    register(entriesManifest(DialectDoris, slices.Concat(sqlEntries, dorisEntries))),
	DialectRedis:    register(entriesManifest(DialectRedis, redisEntries)),
	DialectPostgres: register(entriesManifest(DialectPostgres, postgresParams)),
	DialectMongoDB:  register(mongoManifest()),
	DialectHBase:    register(hbaseManifest()),
}

// ManifestFor returns an independent snapshot; callers cannot mutate the compiler.
func ManifestFor(dialect Dialect) (Manifest, error) {
	c, ok := catalogs[dialect]
	if !ok {
		return Manifest{}, fmt.Errorf("unknown dialect %q", dialect)
	}
	m := c.manifest
	m.Settings = slices.Clone(m.Settings)
	m.Rules = slices.Clone(m.Rules)
	for i := range m.Rules {
		r := &m.Rules[i]
		r.AllowedLevels = slices.Clone(r.AllowedLevels)
		r.Modes = slices.Clone(r.Modes)
		r.Requires = slices.Clone(r.Requires)
		r.DefaultParams = slices.Clone(r.DefaultParams)
	}
	return m, nil
}
