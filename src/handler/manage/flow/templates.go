package flow

import (
	"Yearning-go/src/lib/permission"
	"Yearning-go/src/model"
	"encoding/json"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"slices"
	"strings"
	"unicode/utf8"
)

// Preset is a stable seed key, not a display name or an assignment.
func SeedTemplates(db *gorm.DB) error {
	templates := []struct {
		key, name  string
		production bool
		steps      []Tpl
	}{
		{"production-standard", "生产标准变更", true, []Tpl{{Desc: "开发提交", Type: -1, Auditor: []string{}}, {Desc: "变更审批", Type: 1, Auditor: []string{}}}},
		{"general-single", "通用单级审批", false, []Tpl{{Desc: "提交申请", Type: -1, Auditor: []string{}}, {Desc: "审批并执行", Type: 1, Auditor: []string{}}}},
		{"general-double", "通用两级审批", false, []Tpl{{Desc: "提交申请", Type: -1, Auditor: []string{}}, {Desc: "初审", Type: 0, Auditor: []string{}}, {Desc: "终审并执行", Type: 1, Auditor: []string{}}}},
	}
	return db.Transaction(func(tx *gorm.DB) error {
		for _, item := range templates {
			var count int64
			if err := tx.Model(&model.CoreWorkflowTpl{}).Where("preset=?", item.key).Count(&count).Error; err != nil {
				return err
			}
			if count != 0 {
				continue
			}
			name := item.name
			for suffix := 1; ; suffix++ {
				if err := tx.Model(&model.CoreWorkflowTpl{}).Where("source=?", name).Count(&count).Error; err != nil {
					return err
				}
				if count == 0 {
					break
				}
				name = fmt.Sprintf("%s（预置 %d）", item.name, suffix)
			}
			raw, err := json.Marshal(item.steps)
			if err != nil {
				return err
			}
			if err := tx.Create(&model.CoreWorkflowTpl{Preset: &item.key, Source: name, Steps: raw, Production: item.production, Draft: false, Version: 1}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func validateSteps(input *tplTypes) error {
	input.Source = strings.TrimSpace(input.Source)
	n := len(input.Steps)
	if input.Source == "" || utf8.RuneCountInString(input.Source) > 50 || n < 2 || n > 7 || input.Production && n != 2 {
		return errors.New("请填写流程名称并核对节点数量")
	}

	for i := range input.Steps {
		s := &input.Steps[i]
		s.Production = false
		s.Desc = strings.TrimSpace(s.Desc)
		if s.Desc == "" || utf8.RuneCountInString(s.Desc) > 100 {
			return errors.New("节点名称应为 1 至 100 字")
		}
		if i == 0 {
			if input.Production {
				s.Desc = "开发提交"
			}
			s.Type = -1
			s.Auditor = []string{}
			continue
		}
		if i == n-1 && s.Type != 1 || i < n-1 && s.Type != 0 {
			return errors.New("执行节点必须唯一且位于流程末尾")
		}
		if len(s.Auditor) == 0 {
			s.Auditor = []string{}
		}
		seen := map[string]bool{}
		for _, name := range s.Auditor {
			if strings.TrimSpace(name) == "" || strings.Contains(name, ",") || seen[name] {
				return errors.New("处理人无效或重复")
			}
			seen[name] = true

		}
	}
	return nil
}

func saveTemplate(db *gorm.DB, in tplTypes) error {
	if err := validateSteps(&in); err != nil {
		return err
	}
	raw, err := json.Marshal(in.Steps)
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var existing model.CoreWorkflowTpl
		if in.ID > 0 {
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", in.ID).Take(&existing).Error; err != nil || existing.Version != in.Version {
				return errors.New("流程已变化，请刷新后重试")
			}
			if existing.Production != in.Production {
				return errors.New("不能切换已有流程类型，请新增流程")
			}
			var sources []model.CoreDataSource
			if err := tx.Select("source_id,environment_tag,is_production").Where("flow_id=?", in.ID).Find(&sources).Error; err != nil {
				return err
			}
			var ids []string
			for _, s := range sources {
				if model.ProtectedSource(&s) {
					return errors.New("生产流程不可原地修改，请复制为新流程并由系统管理员切换绑定")
				}
				ids = append(ids, s.SourceId)
			}
			if len(ids) > 0 {
				var pending int64
				if err := tx.Model(&model.CoreSqlOrder{}).Where("source_id IN ? AND status=?", ids, model.OrderStatusAuditing).Count(&pending).Error; err != nil {
					return err
				}
				if pending > 0 {
					return errors.New("该流程仍有审核中的工单，请完成后再修改或复制为新流程")
				}
			}
		}
		var count int64
		if err := tx.Model(&model.CoreWorkflowTpl{}).Where("source=? AND id<>?", in.Source, existing.ID).Count(&count).Error; err != nil {
			return err
		}
		if count != 0 {
			return errors.New("流程名称已存在")
		}
		p := permission.NewPermissionService(tx)
		for _, step := range in.Steps[1:] {
			if len(step.Auditor) == 0 {
				continue
			}
			users, err := p.Candidates(step.requiredRole(in.Production))
			if err != nil {
				return err
			}
			for _, name := range step.Auditor {
				if !slices.Contains(users, name) {
					return errors.New("处理人已停用或缺少节点所需角色")
				}
			}
		}
		if in.ID <= 0 {
			return tx.Create(&model.CoreWorkflowTpl{Source: in.Source, Production: in.Production, Draft: false, Steps: raw, Version: 1}).Error
		}
		return tx.Model(&existing).Updates(map[string]any{"steps": model.JSON(raw), "source": in.Source, "draft": false, "version": existing.Version + 1}).Error
	})
}

func deleteTemplate(db *gorm.DB, id int) error {
	return db.Transaction(func(tx *gorm.DB) error {
		var t model.CoreWorkflowTpl
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", id).Take(&t).Error; err != nil {
			return err
		}
		if t.Preset != nil {
			return errors.New("预置流程可编辑，不能删除")
		}
		var count int64
		if err := tx.Model(&model.CoreDataSource{}).Where("flow_id=?", id).Count(&count).Error; err != nil {
			return err
		}
		if count != 0 {
			return errors.New("流程仍有数据源绑定，请先切换流程")
		}
		return tx.Delete(&t).Error
	})
}
