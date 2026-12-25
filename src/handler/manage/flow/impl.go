package flow

import (
	"Yearning-go/src/lib/permission"
	"Yearning-go/src/model"
	"encoding/json"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"slices"
	"strings"
)

type Tpl struct {
	Production bool     `json:"production,omitempty"`
	Desc       string   `json:"desc"`
	Auditor    []string `json:"auditor"`
	Type       int      `json:"type"`
}

func (step Tpl) requiredRole(production bool) string {
	// General templates combine their final approval with execution.
	if !production && step.Type == 1 {
		return permission.SystemAdmin
	}
	return permission.Approver
}

type tplTypes struct {
	Production bool   `json:"production"`
	Version    uint   `json:"version"`
	Steps      []Tpl  `json:"steps"`
	Source     string `json:"source"`
	ID         int    `json:"id"`
	Relevant   int    `json:"relevant"`
}

func OrderRelation(source_id string) ([]Tpl, error) {
	var s model.CoreDataSource
	if err := model.DB().Where("source_id = ?", source_id).First(&s).Error; err != nil {
		return nil, err
	}
	if model.TestChangeExempt(&s) {
		return []Tpl{}, nil
	}
	steps, _, err := ResolveSteps(model.DB(), &s, "")
	return steps, err
}

// ResolveSteps is shared by previews, submissions, SQL revisions and approval
// actions. Never persist a resolved list back into a role-based template.
func ResolveSteps(db *gorm.DB, s *model.CoreDataSource, submitter string) ([]Tpl, []string, error) {
	if s == nil || s.FlowID <= 0 || model.IsTestEnvironment(s) || model.ConflictingTestSource(s) {
		return nil, nil, errors.New("数据源未绑定有效的审批流程")
	}
	var t model.CoreWorkflowTpl
	if err := db.Where("id=?", s.FlowID).Take(&t).Error; err != nil {
		return nil, nil, errors.New("工单审批流程不存在或读取失败")
	}
	var steps []Tpl
	prod := model.ProtectedSource(s)
	if t.Draft || t.Production != prod || json.Unmarshal(t.Steps, &steps) != nil || len(steps) < 2 {
		return nil, nil, errors.New("流程未配置完成或与数据源环境不匹配")
	}
	if prod {
		return ProductionSteps(db, s, steps, submitter)
	}
	p := permission.NewPermissionService(db)
	for i := 1; i < len(steps); i++ {
		step := &steps[i]
		names, err := p.Candidates(step.requiredRole(false))
		if err != nil {
			return nil, nil, err
		}
		step.Auditor = slices.DeleteFunc(names, func(name string) bool {
			return name == submitter || len(step.Auditor) > 0 && !slices.Contains(step.Auditor, name)
		})
		if len(step.Auditor) == 0 {
			return nil, nil, fmt.Errorf("节点「%s」没有符合条件的处理人，请检查角色", step.Desc)
		}
	}
	return steps, nil, nil
}

// Explicit names can narrow but never extend current role membership.
func ProductionSteps(db *gorm.DB, s *model.CoreDataSource, steps []Tpl, submitter string) ([]Tpl, []string, error) {
	if len(steps) != 2 || s.FlowID <= 0 {
		return nil, nil, errors.New("生产源必须绑定开发提交和变更审批两步模板")
	}
	p := permission.NewPermissionService(db)
	reviewers, err := p.Candidates(permission.Approver)
	if err != nil {
		return nil, nil, err
	}
	executors, err := p.Candidates(permission.SystemAdmin)
	if err != nil {
		return nil, nil, err
	}
	reviewers = slices.DeleteFunc(reviewers, func(u string) bool {
		return u == submitter || strings.Contains(u, ",") || len(steps[1].Auditor) > 0 && !slices.Contains(steps[1].Auditor, u)
	})
	if submitter != "" {
		executors = slices.DeleteFunc(executors, func(u string) bool { return u == submitter || strings.Contains(u, ",") })
		reviewers = slices.DeleteFunc(reviewers, func(u string) bool { return len(executors) == 0 || len(executors) == 1 && executors[0] == u })
		if len(reviewers) == 0 {
			return nil, nil, errors.New("缺少独立审批人或执行管理员，请检查角色和流程名单")
		}
	}
	steps[0].Production = true
	steps[0].Desc = "开发提交"
	steps[0].Auditor = []string{}
	steps[1].Desc = "审批角色任一人通过"
	steps[1].Auditor = reviewers
	return steps, executors, nil
}
