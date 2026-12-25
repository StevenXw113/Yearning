package user

import (
	"Yearning-go/src/handler/common"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/lib/permission"
	"Yearning-go/src/lib/sso"
	"Yearning-go/src/model"
	"encoding/json"
	"errors"
	"github.com/cookieY/yee"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"slices"
	"strings"
)

type roleSettings struct {
	Username string   `json:"username"`
	Reason   string   `json:"reason,omitempty"`
	Version  uint     `json:"version"`
	Disabled bool     `json:"disabled"`
	Roles    []string `json:"roles"`
}

func MyAccess(c yee.Context) error {
	user := new(factory.Token).JwtParse(c).Username
	roles := permission.NewPermissionService(model.DB()).Roles(user)
	if len(roles) == 0 {
		return c.JSON(403, common.ERR_COMMON_TEXT_MESSAGE("账号不可用"))
	}
	return c.JSON(200, common.SuccessPayload(map[string]any{"roles": roles, "admin": slices.Contains(roles, permission.SystemAdmin), "other": map[string]any{"production_audit_tags": model.GloOther.Load().ProductionAuditTags}}))
}

func settings(db *gorm.DB, ac *model.CoreMember) (roleSettings, error) {
	roles, err := permission.NewPermissionService(db).MemberRoles(ac)
	return roleSettings{Username: ac.Username, Version: ac.RoleVersion, Disabled: ac.Disabled, Roles: roles}, err
}
func RoleSettings(c yee.Context) error {
	var ac model.CoreMember
	db := model.DB()
	if err := db.Select("id,username,disabled,role_version").Where("username=?", c.QueryParam("user")).Take(&ac).Error; err != nil {
		return c.JSON(200, common.ERR_COMMON_MESSAGE(err))
	}
	out, err := settings(db, &ac)
	if err != nil {
		return c.JSON(200, common.ERR_COMMON_MESSAGE(err))
	}
	return c.JSON(200, common.SuccessPayload(out))
}
func UpdateRoleSettings(c yee.Context) error {
	actor := new(factory.Token).JwtParse(c).Username
	var in roleSettings
	if c.Bind(&in) != nil || in.Roles == nil || strings.TrimSpace(in.Reason) == "" || len([]rune(in.Reason)) > 256 {
		return c.JSON(200, common.ERR_COMMON_TEXT_MESSAGE("请核对角色设置"))
	}
	err := model.DB().Transaction(func(tx *gorm.DB) error { return replaceRoles(tx, actor, in) })
	if err != nil {
		return c.JSON(200, common.ERR_COMMON_MESSAGE(err))
	}
	if in.Disabled {
		sso.RevokeMember(in.Username)
	}
	return c.JSON(200, common.SuccessPayLoadToMessage("角色与平台状态已更新"))
}
func replaceRoles(tx *gorm.DB, actor string, in roleSettings) error {
	if strings.EqualFold(in.Username, actor) || in.Username == "" || in.Roles == nil {
		return errors.New("不能修改自己的角色与平台状态")
	}
	var manager, ac model.CoreMember
	// Lock and verify a different active administrator before every write. This also
	// protects the last administrator when two administrators try to revoke one another.
	if tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("username=?", actor).Take(&manager).Error != nil || manager.Disabled || manager.Username != actor || !permission.NewPermissionService(tx).HasRole(actor, permission.SystemAdmin) {
		return errors.New("仅系统管理员可设置角色")
	}
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("username=?", in.Username).Take(&ac).Error; err != nil {
		return err
	}
	if ac.Username == model.LocalAdminUsername {
		return errors.New("常驻本地管理员仅可通过主机配置管理")
	}
	if ac.ID == manager.ID || ac.Username != in.Username || ac.RoleVersion != in.Version {
		return errors.New("账号信息已变化，请刷新后重试")
	}
	before, err := settings(tx, &ac)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	var rows []model.CoreMemberRole
	for _, r := range in.Roles {
		if !permission.ValidRole(r) || seen[r] {
			return errors.New("无效或重复的角色")
		}
		seen[r] = true
		if r != permission.Tester {
			rows = append(rows, model.CoreMemberRole{MemberID: ac.ID, Role: r})
		}
	}
	if err := tx.Where("member_id=?", ac.ID).Delete(&model.CoreMemberRole{}).Error; err != nil {
		return err
	}
	if len(rows) > 0 {
		if err := tx.Create(&rows).Error; err != nil {
			return err
		}
	}
	ac.RoleVersion++
	if ac.Disabled != in.Disabled {
		ac.SessionVersion++
	}
	ac.Disabled = in.Disabled
	if err := tx.Model(&ac).Select("role_version", "disabled", "session_version").Updates(&ac).Error; err != nil {
		return err
	}
	after, err := settings(tx, &ac)
	if err != nil {
		return err
	}
	prev, _ := json.Marshal(before)
	next, _ := json.Marshal(after)
	return tx.Create(&model.CoreMemberRoleEvent{Actor: actor, Reason: strings.TrimSpace(in.Reason), MemberID: ac.ID, Before: prev, After: next}).Error
}
