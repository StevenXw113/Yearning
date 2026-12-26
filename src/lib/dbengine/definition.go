package dbengine

import (
	"fmt"

	"Yearning-go/src/model"
	"engine/api"
	"engine/ruleset"
)

// ResolveDefinition is the common validation and compilation boundary for rule
// management, source binding and dispatch. Neither envelope can retarget a rule.
func ResolveDefinition(dbType int, rule *model.CoreRules) (*ruleset.Definition, *api.AuditRole, error) {
	adapter := For(dbType)
	dialect := ruleset.Dialect(adapter.Kind())
	if rule == nil || dialect == "" || rule.Dialect != string(dialect) || rule.Scope != string(ruleset.ScopeDataSource) {
		return nil, nil, fmt.Errorf("%s 数据源仅接受同方言 data_source 规则集", dialect)
	}
	if rule.DefaultKey != nil && *rule.DefaultKey != rule.Dialect {
		return nil, nil, fmt.Errorf("默认规则集标识与方言不一致")
	}
	def, err := ruleset.DecodeStrict(rule.Definition)
	if err != nil {
		return nil, nil, err
	}
	if def.Dialect != dialect || def.Scope != ruleset.ScopeDataSource {
		return nil, nil, fmt.Errorf("规则定义与规则集方言或作用域不一致")
	}
	role, err := ruleset.Compile(def)
	if err != nil {
		return nil, nil, err
	}
	if rule.DefaultKey != nil {
		manifest, err := ruleset.ManifestFor(dialect)
		if err != nil {
			return nil, nil, err
		}
		for _, entry := range manifest.Rules {
			if entry.Effect == "permission" && def.Enabled(entry.ID) {
				return nil, nil, fmt.Errorf("%s 默认规则集禁止启用权限 %s", dialect, entry.ID)
			}
		}
	}
	return &def, role, nil
}
