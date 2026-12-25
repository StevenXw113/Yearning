package permission

import (
	"Yearning-go/src/model"
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"slices"
	"strings"
)

const (
	Tester      = "tester"
	Developer   = "developer"
	Approver    = "approver"
	Auditor     = "auditor"
	SystemAdmin = "system_admin"
)

func ValidRole(role string) bool {
	switch role {
	case Tester, Developer, Approver, Auditor, SystemAdmin:
		return true
	}
	return false
}

func DefaultRoles() []string {
	return []string{Tester}
}

func (p *PermissionService) MemberRoles(ac *model.CoreMember) ([]string, error) {
	roles := DefaultRoles()
	var rows []model.CoreMemberRole
	if err := p.db.Where("member_id=?", ac.ID).Order("role").Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, r := range rows {
		if ValidRole(r.Role) && r.Role != Tester {
			roles = append(roles, r.Role)
		}
	}
	return roles, nil
}

// Always check the current account and membership; tokens do not carry privileges.
func (p *PermissionService) Roles(user string) []string {
	if user == "" || p == nil || p.db == nil {
		return nil
	}
	var ac model.CoreMember
	if p.db.Select("id,username,disabled").Where("username=?", user).Take(&ac).Error != nil || ac.Disabled || ac.Username != user {
		return nil
	}
	roles, err := p.MemberRoles(&ac)
	if err != nil {
		return nil
	}
	return roles
}
func (p *PermissionService) HasRole(user, role string) bool {
	if !ValidRole(role) {
		return false
	}
	roles := p.Roles(user)
	return slices.Contains(roles, role) || slices.Contains(roles, SystemAdmin)
}

func (p *PermissionService) Candidates(role string) ([]string, error) {
	if role != Approver && role != SystemAdmin {
		return nil, errors.New("无效流程角色")
	}
	var users []string
	err := p.db.Model(&model.CoreMember{}).Where("disabled=false AND EXISTS (SELECT 1 FROM core_member_roles r WHERE r.member_id=core_members.id AND BINARY r.role IN ?)", []string{role, SystemAdmin}).Order("username").Pluck("username", &users).Error
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(users, func(u string) bool { return u == "" || strings.TrimSpace(u) != u || strings.Contains(u, ",") }), nil
}

func productionWrite(s *model.CoreDataSource) bool {
	return model.ProtectedSource(s) && !model.ConflictingTestSource(s) && (s.IsQuery == 0 || s.IsQuery == 2)
}
func (p *PermissionService) CanSubmitProduction(user string, s *model.CoreDataSource) bool {
	return productionWrite(s) && p.HasRole(user, Developer)
}
func (p *PermissionService) CreatePermissionList(user string) *model.PermissionList {
	out := &model.PermissionList{}
	roles := p.Roles(user)
	if len(roles) == 0 {
		return out
	}
	admin := slices.Contains(roles, SystemAdmin)
	developer := slices.Contains(roles, Developer)
	var sources []model.CoreDataSource
	if p.db.Select("id,source_id,is_query,environment_tag,is_production").Find(&sources).Error != nil {
		return out
	}
	for i := range sources {
		s := &sources[i]
		if s.ID == 0 || s.SourceId == "" || model.ConflictingTestSource(s) {
			continue
		}
		test := model.TestChangeExempt(s) && !model.ProtectedSource(s)
		if (admin || test) && (s.IsQuery == 1 || s.IsQuery == 2 && !model.ProtectedSource(s)) {
			out.QuerySource = append(out.QuerySource, s.SourceId)
		}
		if (s.IsQuery == 0 || s.IsQuery == 2) && (admin || developer && (test || productionWrite(s))) {
			out.DDLSource = append(out.DDLSource, s.SourceId)
			out.DMLSource = append(out.DMLSource, s.SourceId)
		}
	}
	return out
}

// Caller holds the member lock; bootstrap never runs for a returning member.
func GrantInitialAdmin(tx *gorm.DB, m *model.CoreMember, source string) error {
	p := NewPermissionService(tx)
	roles, err := p.MemberRoles(m)
	if err != nil {
		return err
	}
	if slices.Contains(roles, SystemAdmin) {
		return errors.New("成员已是系统管理员")
	}
	before, _ := json.Marshal(map[string]any{"roles": roles, "disabled": m.Disabled})
	if err := tx.Create(&model.CoreMemberRole{MemberID: m.ID, Role: SystemAdmin}).Error; err != nil {
		return err
	}
	m.RoleVersion++
	if err := tx.Model(m).Update("role_version", m.RoleVersion).Error; err != nil {
		return err
	}
	after, _ := json.Marshal(map[string]any{"roles": append(roles, SystemAdmin), "disabled": m.Disabled})
	return tx.Create(&model.CoreMemberRoleEvent{MemberID: m.ID, Actor: source, Reason: source, Before: before, After: after}).Error
}
