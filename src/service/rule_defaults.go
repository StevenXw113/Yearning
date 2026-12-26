package service

import (
	"encoding/json"
	"fmt"

	"Yearning-go/src/lib/dbengine"
	"Yearning-go/src/model"
	"engine/api"
	"engine/ruleset"
	"gorm.io/gorm"
)

// Only bootstrap missing defaults. Once created, each dialect owns its row;
// subsequent starts never copy the installation template over an edited policy.
func seedRuleDefaults(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		var existing []model.CoreRules
		if err := tx.Select("default_key,dialect").Where("default_key IS NOT NULL").Find(&existing).Error; err != nil {
			return err
		}
		seeded := make(map[string]bool, len(existing))
		for _, r := range existing {
			if r.DefaultKey == nil || *r.DefaultKey != r.Dialect {
				return fmt.Errorf("默认规则集方言不匹配: %s", r.Dialect)
			}
			seeded[r.Dialect] = true
		}

		for _, e := range api.Engines() {
			if seeded[e.Kind] {
				continue
			}
			row, err := newRuleDefault(e)
			if err != nil {
				return err
			}
			if err := tx.Create(row).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func newRuleDefault(e api.EngineDescriptor) (*model.CoreRules, error) {
	// The engine catalog selects only controls implemented by the target type.
	// The scan baseline matches the platform cap; no operations are granted.
	base := &api.AuditRole{DmlMaxInsertRows: 10, DdlMaxKeyParts: 5, DdlMaxKey: 5, DdlMaxCharLength: 10, MaxTableNameLen: 10, MaxAffectRows: 1000}
	def, err := ruleset.FromRole(ruleset.Dialect(e.Kind), base)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(def)
	if err != nil {
		return nil, err
	}
	row := &model.CoreRules{DefaultKey: &e.Kind, Dialect: e.Kind, Scope: string(ruleset.ScopeDataSource), Desc: e.Name + " 默认规则集", Version: 1, Definition: data}
	if _, _, err := dbengine.ResolveDefinition(e.DBType, row); err != nil {
		return nil, fmt.Errorf("%s 默认规则集: %w", e.Name, err)
	}
	return row, nil
}
