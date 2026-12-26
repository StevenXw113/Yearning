package ruleset

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"engine/api"
)

func levelsFor(dialect Dialect, role *api.AuditRole) *map[string]string {
	switch dialect {
	case DialectMongoDB:
		return &role.MongoRules.RuleLevels
	case DialectRedis:
		return &role.RedisRules.RuleLevels
	case DialectHBase:
		return &role.HBaseRules.RuleLevels
	case DialectPostgres:
		return &role.PostgresRules.RuleLevel
	default:
		return &role.RuleLevels
	}
}

// Compile checks every supplied entry, including inactive parameters, before
// exposing a role. The catalog, not the input, determines each target field.
func Compile(d Definition) (*api.AuditRole, error) {
	c, ok := catalogs[d.Dialect]
	if !ok {
		return nil, fmt.Errorf("unknown dialect %q", d.Dialect)
	}
	if d.Scope != c.manifest.Scope {
		return nil, fmt.Errorf("invalid dialect or scope for %s", d.Dialect)
	}
	role := new(api.AuditRole)
	if d.Dialect == DialectMongoDB {
		limit := mongoMaxAffectRows
		if d.Settings.MaxAffectRows < limit.Min || d.Settings.MaxAffectRows > limit.Max {
			return nil, fmt.Errorf("%s 必须在 %d–%d 之间", limit.Key, limit.Min, limit.Max)
		}
		role.MongoMaxAffectRows = int32(d.Settings.MaxAffectRows)
	} else if d.Settings != (Settings{}) {
		return nil, fmt.Errorf("%s 不支持该 settings", d.Dialect)
	}
	if d.Dialect == DialectPostgres {
		role.RuleEnabled = make(map[string]bool)
	}
	selected := make(map[string]Rule, len(d.Rules))
	for _, r := range d.Rules {
		if _, ok := c.ids[r.ID]; !ok {
			return nil, fmt.Errorf("unknown rule %q", r.ID)
		}
		if _, dup := selected[r.ID]; dup {
			return nil, fmt.Errorf("duplicate rule %q", r.ID)
		}
		selected[r.ID] = r
	}
	fields := reflect.ValueOf(role).Elem()
	levels := levelsFor(d.Dialect, role)
	for i, meta := range c.manifest.Rules {
		r, present := selected[meta.ID]
		if meta.Effect == "finding" {
			role.RuleEnabled[meta.ID] = r.Enabled
		}
		if !present {
			continue
		}
		if !slices.Contains(meta.AllowedLevels, string(r.Level)) {
			return nil, fmt.Errorf("%s 不允许级别 %s", r.ID, r.Level)
		}
		v, err := meta.value(r)
		if err != nil {
			return nil, err
		}
		if err := validateParam(d.Dialect, meta, v); err != nil {
			return nil, err
		}
		// The two DROP switches represent permissions in AuditRole. An omitted
		// rule must never grant a permission; only an explicit false does.
		if meta.Inverted {
			fields.FieldByIndex(c.fields[i]).SetBool(!r.Enabled)
		}
		// An SQL allow switch enforces its check when false, so its level
		// remains meaningful even when the permission is off.
		if r.Level != meta.DefaultLevel && (r.Enabled || meta.Effect == "allow") {
			if *levels == nil {
				*levels = make(map[string]string)
			}
			(*levels)[meta.AuditRoleField] = string(r.Level)
		}
		if !r.Enabled {
			continue
		}
		for _, id := range meta.Requires {
			if !selected[id].Enabled {
				return nil, fmt.Errorf("%s 必须启用 %s", r.ID, id)
			}
		}
		if meta.Effect == "finding" || meta.Inverted {
			continue
		}
		field := fields.FieldByIndex(c.fields[i])
		field.Set(reflect.ValueOf(v).Convert(field.Type()))
	}
	if c.manifest.RequireEnabled && !slices.ContainsFunc(d.Rules, func(r Rule) bool { return r.Enabled }) {
		return nil, fmt.Errorf("%s 必须至少启用一条规则", d.Dialect)
	}
	if err := api.ValidateRules(string(d.Dialect), role); err != nil {
		return nil, err
	}
	return role, nil
}

// FromRole projects an installation template onto one dialect. Only bootstrap
// may substitute the HBase scan ceiling for an empty policy, never Compile.
func FromRole(dialect Dialect, role *api.AuditRole) (Definition, error) {
	c, ok := catalogs[dialect]
	if !ok {
		return Definition{}, fmt.Errorf("unknown dialect %q", dialect)
	}
	if role == nil {
		role = new(api.AuditRole)
	}
	if dialect == DialectHBase && !role.HBaseRules.HasPolicy() {
		template := *role
		template.MaxScanRows = api.HBaseMaxRows
		role = &template
	}
	if err := api.ValidateRules(string(dialect), role); err != nil {
		return Definition{}, err
	}
	d := Definition{Dialect: dialect, Scope: ScopeDataSource, Rules: []Rule{}}
	if dialect == DialectMongoDB {
		d.Settings.MaxAffectRows = int(role.MongoMaxAffectRows)
	}
	fields := reflect.ValueOf(role).Elem()
	levels := *levelsFor(dialect, role)
	for i, meta := range c.manifest.Rules {
		r := Rule{ID: meta.ID, Level: meta.DefaultLevel}
		if meta.Effect == "finding" {
			enabled, explicit := role.RuleEnabled[meta.ID]
			r.Enabled = enabled || !explicit && meta.DefaultEnabled
		} else {
			field := fields.FieldByIndex(c.fields[i])
			r.Enabled = !field.IsZero()
			if meta.Inverted {
				// An explicit disabled check is the only representation of a grant.
				r.Enabled = !r.Enabled
			} else if !r.Enabled && !(meta.Effect == "allow" && levels[meta.AuditRoleField] != "") {
				continue
			}
			if meta.ParamType != ParamTypeNone {
				data, err := json.Marshal(map[string]any{meta.ParamKey: field.Interface()})
				if err != nil {
					return Definition{}, err
				}
				r.Params = data
			}
		}
		level := levels[meta.AuditRoleField]
		if level != "" {
			r.Level = Level(level)
		}
		d.Rules = append(d.Rules, r)
	}
	if _, err := Compile(d); err != nil {
		return Definition{}, err
	}
	return d, nil
}

func validateParam(dialect Dialect, meta ManifestRule, v any) error {
	if v == nil || meta.ParamType == ParamTypeNone {
		return nil
	}
	if dialect == DialectHBase && meta.ParamType == ParamTypeString {
		return api.ValidateHBaseAllowlist(meta.ID, v.(string))
	}
	switch meta.ID {
	case "mongo.index_name_spec":
		if _, err := regexp.Compile(v.(string)); err != nil {
			return fmt.Errorf("%s: %w", meta.ID, err)
		}
	case "RedisDbScope":
		a, b, interval := strings.Cut(v.(string), "-")
		if !interval {
			b = a
		}
		lo, e1 := strconv.Atoi(strings.TrimSpace(a))
		hi, e2 := strconv.Atoi(strings.TrimSpace(b))
		if e1 != nil || e2 != nil || lo < 0 || lo > hi {
			return fmt.Errorf("无效 RedisDbScope")
		}
	case "PostgresProtectedObjects", "PostgresSensitiveColumns":
		parts := 2
		if meta.ID == "PostgresSensitiveColumns" {
			parts = 3
		}
		names := strings.FieldsFunc(v.(string), func(r rune) bool { return r == ',' || r == '\n' || r == ' ' })
		if len(names) == 0 {
			return fmt.Errorf("%s 需要完整名称", meta.ID)
		}
		for _, name := range names {
			items := strings.Split(name, ".")
			if len(items) != parts || slices.Contains(items, "") || strings.ContainsAny(name, "*?\t\r") {
				return fmt.Errorf("%s 需要完整名称，不允许通配符", meta.ID)
			}
		}
	case "PostgresMaxWorkMemKB":
		if n := v.(int); n != 0 && n < 64 {
			return fmt.Errorf("PostgresMaxWorkMemKB 必须为 0 或至少 64")
		}
	case "PostgresGovernanceJSON", "PostgresCapabilityJSON":
		text := v.(string)
		if raw := jsontext.Value(text); !raw.IsValid() || raw.Kind() != '{' {
			return fmt.Errorf("%s 必须为 JSON 对象", meta.ID)
		}
		var cfg api.PostgresRules
		if meta.ID == "PostgresGovernanceJSON" {
			cfg.PostgresGovernanceJSON = text
		} else {
			cfg.PostgresCapabilityJSON = text
		}
		return api.ValidatePostgresRules(cfg)
	}
	return nil
}
