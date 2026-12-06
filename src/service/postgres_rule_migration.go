package service

import (
	"bytes"
	"encoding/json"
	"engine/api"
	"fmt"

	"Yearning-go/src/model"
	"gorm.io/gorm"
)

// Rewrite persisted keys once; the runtime accepts only the current rule IDs.
func migratePostgresRuleIDs() error {
	ids := map[string]string{}
	for _, rule := range api.PostgresCatalog() {
		ids[rule.Reference] = rule.ID
	}
	return model.DB().Transaction(func(tx *gorm.DB) error {
		for _, target := range []struct {
			table   string
			columns []string
		}{
			{"core_global_configurations", []string{"audit_role"}},
			{"core_rules", []string{"audit_role"}},
			{"core_rule_set_histories", []string{"before", "after"}},
		} {
			for _, column := range target.columns {
				var rows []struct {
					ID    uint
					Value []byte
				}
				if err := tx.Table(target.table).Select("id, `" + column + "` AS value").Find(&rows).Error; err != nil {
					return err
				}
				for _, row := range rows {
					if len(bytes.TrimSpace(row.Value)) == 0 || bytes.Equal(bytes.TrimSpace(row.Value), []byte("null")) {
						continue
					}
					var value any
					decoder := json.NewDecoder(bytes.NewReader(row.Value))
					decoder.UseNumber()
					if err := decoder.Decode(&value); err != nil {
						return fmt.Errorf("migrate PostgreSQL rules %s/%d: %w", target.table, row.ID, err)
					}
					if !rewritePostgresRuleKeys(value, ids) {
						continue
					}
					data, err := json.Marshal(value)
					if err != nil {
						return err
					}
					if err := tx.Table(target.table).Where("id = ?", row.ID).Update(column, data).Error; err != nil {
						return err
					}
				}
			}
		}
		return nil
	})
}

func rewritePostgresRuleKeys(value any, ids map[string]string) bool {
	changed := false
	switch node := value.(type) {
	case map[string]any:
		if postgres, ok := node["postgres"].(map[string]any); ok {
			if enabled, exists := postgres["PostgresSelectStar"].(bool); exists {
				flags, ok := postgres["RuleEnabled"].(map[string]any)
				if !ok {
					flags = map[string]any{}
					postgres["RuleEnabled"] = flags
				}
				_, documented := flags["PG-QRY-008"]
				if _, exists := flags["PostgresSelectStar"]; !exists && !documented {
					flags["PostgresSelectStar"] = enabled
				}
				delete(postgres, "PostgresSelectStar")
				changed = true
			}
			if levels, ok := postgres["RuleLevel"].(map[string]any); ok {
				for old, next := range map[string]string{"PostgresMaxPlanCost": "PostgresScanCost", "PostgresMaxPlanRows": "PostgresUpstreamCost", "PostgresMaxOffset": "PostgresPagination"} {
					if level, exists := levels[old]; exists {
						if _, configured := levels[next]; !configured {
							levels[next] = level
						}
						delete(levels, old)
						changed = true
					}
				}
			}
		}
		for key, child := range node {
			if key == "RuleEnabled" || key == "RuleLevel" {
				if values, ok := child.(map[string]any); ok {
					for old, next := range ids {
						if saved, exists := values[old]; exists {
							if _, configured := values[next]; !configured {
								values[next] = saved
							}
							delete(values, old)
							changed = true
						}
					}
				}
			}
			if rewritePostgresRuleKeys(child, ids) {
				changed = true
			}
		}
	case []any:
		for _, child := range node {
			if rewritePostgresRuleKeys(child, ids) {
				changed = true
			}
		}
	}
	return changed
}
