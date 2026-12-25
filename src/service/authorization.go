package service

import (
	"Yearning-go/src/handler/manage/flow"
	"Yearning-go/src/model"
	"encoding/json"
	"gorm.io/gorm"
)

// Remove only the old authorization stores. No old assignment is imported.
// Keep template IDs and explicit allowlists; the runtime checks every name against live roles.
func resetOldAuthorization(db *gorm.DB) error {
	m := db.Migrator()
	if m.HasTable("core_permission_groups") && m.HasTable(&model.CoreWorkflowTpl{}) {
		if err := db.Transaction(func(tx *gorm.DB) error {
			var templates []model.CoreWorkflowTpl
			if err := tx.Where(`draft = true OR JSON_CONTAINS_PATH(steps, 'one', '$[*].groups') OR
 (production=true AND (JSON_UNQUOTE(JSON_EXTRACT(steps,'$[0].desc')) <> '开发提交' OR JSON_UNQUOTE(JSON_EXTRACT(steps,'$[1].desc')) <> '变更审批'))`).Find(&templates).Error; err != nil {
				return err
			}
			for _, tpl := range templates {
				var steps []flow.Tpl
				if err := json.Unmarshal(tpl.Steps, &steps); err != nil {
					return err
				}
				if tpl.Production && len(steps) == 2 {
					steps[0].Desc = "开发提交"
					steps[1].Desc = "变更审批"
				}
				raw, err := json.Marshal(steps)
				if err != nil {
					return err
				}
				if err := tx.Model(&tpl).Updates(map[string]any{"steps": model.JSON(raw), "version": gorm.Expr("version+1"), "draft": len(steps) < 2}).Error; err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return err
		}
	}
	// The MySQL migrator's DropTable tries to unwrap *sql.DB and disables foreign-key checks.
	// Use a single fixed DDL statement through the normal application pool instead.
	for _, table := range []string{"core_graineds", "core_role_groups", "core_source_roles", "core_grant_events", "core_permission_groups"} {
		if m.HasTable(table) {
			return db.Exec("DROP TABLE IF EXISTS core_graineds, core_role_groups, core_source_roles, core_grant_events, core_permission_groups").Error
		}
	}
	return nil
}
