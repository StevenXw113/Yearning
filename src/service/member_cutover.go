package service

import (
	"Yearning-go/src/lib/localadmin"
	"Yearning-go/src/lib/permission"
	"Yearning-go/src/model"
	"encoding/json"
	"errors"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"os"
	"slices"
	"strconv"
	"time"
)

// An offline recovery may only promote a verified, recently signed-in SSO member.
func RecoverMember(db *gorm.DB, uid int64) error {
	if !model.C.SSO.Enable || uid <= 0 {
		return errors.New("需要启用 SSO 并指定有效的 user_id")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var m model.CoreMember
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("subject=? AND disabled=false AND last_login_at>=?", model.MemberSubject(uid), time.Now().Add(-15*time.Minute)).Take(&m).Error; err != nil {
			return errors.New("只能恢复最近 15 分钟成功登录的有效成员")
		}
		return permission.GrantInitialAdmin(tx, &m, "offline-recovery")
	})
}

// Only called by the offline maintenance command, never during HTTP requests.
func loadMaintenanceProvider(db *gorm.DB) error {
	if model.OIDCManagementLock() != "" {
		return nil
	}
	var cfg model.CoreGlobalConfiguration
	if err := db.Select("oidc_provider").First(&cfg).Error; err != nil {
		return err
	}
	return model.ApplyPlatformOIDC(cfg.OIDCProvider)
}

func legacyAccountFilter(columns []string) (string, error) {
	const nonSeed = "username IS NULL OR BINARY username <> 'admin'"
	if slices.Contains(columns, "username") {
		if slices.Contains(columns, "oidc_identity") {
			return nonSeed + " OR oidc_identity IS NOT NULL", nil
		}
		// Pre-OIDC CoreAccount has an ID and password but no identity column.
		if slices.Contains(columns, "id") && slices.Contains(columns, "password") {
			return nonSeed, nil
		}
	}
	return "", errors.New("无法识别旧账号表结构，请人工核对后再清理")
}

// Explicit finalization only. Never drop identities, grants or history on ordinary startup.
func FinalizeMembers(db *gorm.DB) error {
	if err := loadMaintenanceProvider(db); err != nil {
		return err
	}
	if !model.EnterpriseEnabled() {
		return errors.New("未启用企业统一登录")
	}
	var admins []model.CoreMember
	if err := db.Model(&model.CoreMember{}).Joins("JOIN core_member_roles r ON r.member_id=core_members.id").Where("r.role=? AND disabled=false AND last_login_at>=?", permission.SystemAdmin, time.Now().Add(-15*time.Minute)).Find(&admins).Error; err != nil {
		return err
	}
	ready := false
	for _, m := range admins {
		if currentEnterpriseMember(m) {
			ready = true
		}
	}
	if !ready {
		return errors.New("请先在当前统一平台完成管理员登录验证")
	}
	// The managed installation only has the seed account. Larger installations require an audited mapping.
	for _, q := range []struct{ table, filter string }{
		{"core_accounts", ""},
		{"core_account_roles", "1=1"}, {"core_role_events", "1=1"},
	} {
		var exists int64
		if err := db.Table("information_schema.tables").Where("table_schema=DATABASE() AND table_name=?", q.table).Count(&exists).Error; err != nil {
			return err
		}
		if exists == 0 {
			continue
		}
		if q.table == "core_accounts" {
			var columns []string
			if err := db.Table("information_schema.columns").Where("table_schema=DATABASE() AND table_name=?", q.table).Pluck("column_name", &columns).Error; err != nil {
				return err
			}
			filter, err := legacyAccountFilter(columns)
			if err != nil {
				return err
			}
			q.filter = filter
			var accounts int64
			if err := db.Table(q.table).Count(&accounts).Error; err != nil {
				return err
			}
			if accounts > 1 {
				return errors.New("存在多个旧账号，请先完成移交")
			}
		}
		var count int64
		if err := db.Table(q.table).Where(q.filter).Count(&count).Error; err != nil {
			return err
		}
		if count != 0 {
			return errors.New("存在未移交的旧成员、角色或审计记录，已拒绝清理")
		}
	}
	return db.Exec("DROP TABLE IF EXISTS core_account_roles, core_role_events, core_accounts").Error
}

func currentEnterpriseMember(m model.CoreMember) bool {
	if model.C.OIDC.Enable {
		return model.ValidOIDCSubject(m.SSOUserID) && m.Subject == model.OIDCSubject(m.SSOUserID)
	}
	id, err := strconv.ParseInt(m.SSOUserID, 10, 64)
	return err == nil && id > 0 && model.MemberSubject(id) == m.Subject
}

// Prevent replacing a running installation with an unmanageable one.
func checkAdminSetup(db *gorm.DB) error {
	if err := syncLocalAdmin(db); err != nil {
		return err
	}
	if model.C.LocalAdmin.Enable {
		return nil
	}
	if !model.EnterpriseEnabled() {
		return errors.New("没有可用的登录方式")
	}
	if (model.C.OIDC.Enable && len(model.C.OIDC.AdminSubjects) > 0) || (model.C.SSO.Enable && len(model.C.SSO.Bootstrap.AdminUserIDs) > 0) {
		return nil
	}
	var admins []model.CoreMember
	if err := db.Model(&model.CoreMember{}).Joins("JOIN core_member_roles r ON r.member_id=core_members.id").Where("r.role=? AND disabled=false", permission.SystemAdmin).Find(&admins).Error; err != nil {
		return err
	}
	for _, m := range admins {
		if currentEnterpriseMember(m) {
			return nil
		}
	}
	return errors.New("当前 SSO 应用没有有效管理员，请按协议配置 OIDC_ADMIN_SUBJECTS 或 SSO_BOOTSTRAP_ADMIN_IDS")
}

// Retire the previous identity without reusing its actor key or losing audit attribution.
func retireOldLogin(tx *gorm.DB) error {
	var m model.CoreMember
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("BINARY username=? AND BINARY subject=? AND COALESCE(sso_user_id,'')=''", "emergency_admin", "local:emergency_admin").Take(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	roles, err := permission.NewPermissionService(tx).MemberRoles(&m)
	if err != nil {
		return err
	}
	if err := tx.Where("member_id=?", m.ID).Delete(&model.CoreMemberRole{}).Error; err != nil {
		return err
	}
	if err := recordLocalState(tx, &m, roles, []string{}, true, "旧登录身份已注销"); err != nil {
		return err
	}
	return tx.Delete(&m).Error
}

func recordLocalState(tx *gorm.DB, m *model.CoreMember, beforeRoles, afterRoles []string, disabled bool, reason string) error {
	before, _ := json.Marshal(map[string]any{"roles": beforeRoles, "disabled": m.Disabled})
	m.Disabled = disabled
	m.RoleVersion++
	m.SessionVersion++
	if err := tx.Model(m).Select("disabled", "role_version", "session_version").Updates(m).Error; err != nil {
		return err
	}
	after, _ := json.Marshal(map[string]any{"roles": afterRoles, "disabled": disabled})
	return tx.Create(&model.CoreMemberRoleEvent{MemberID: m.ID, Actor: "local-config", Reason: reason, Before: before, After: after}).Error
}

func syncLocalAdmin(db *gorm.DB) error {
	const localAdminName = "本地管理员"
	const variable = "YEARNING_LOCAL_ADMIN_INITIAL_PASSWORD"
	initial := os.Getenv(variable)
	os.Unsetenv(variable)
	return db.Transaction(func(tx *gorm.DB) error {
		if err := retireOldLogin(tx); err != nil {
			return err
		}
		enabled := model.C.LocalAdmin.Enable
		var members []model.CoreMember
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("username=? OR subject=?", model.LocalAdminUsername, model.LocalAdminSubject).Find(&members).Error; err != nil {
			return err
		}
		if len(members) == 0 {
			if !enabled {
				return nil
			}
			if !localadmin.ValidPassword(initial) {
				return errors.New("首次启用常驻管理员须通过 YEARNING_LOCAL_ADMIN_INITIAL_PASSWORD 设置 15 个字符以上、最多 72 字节的初始密码")
			}
			hash, err := bcrypt.GenerateFromPassword([]byte(initial), localadmin.Cost)
			if err != nil {
				return err
			}
			m := model.CoreMember{Username: model.LocalAdminUsername, Subject: model.LocalAdminSubject, LoginName: model.LocalAdminUsername, RealName: localAdminName}
			if err := tx.Create(&m).Error; err != nil {
				return err
			}
			if err := tx.Create(&model.CoreLocalCredential{MemberID: m.ID, PasswordHash: string(hash)}).Error; err != nil {
				return err
			}
			return permission.GrantInitialAdmin(tx, &m, "local-admin-bootstrap")
		}
		m := &members[0]
		if len(members) != 1 || !m.IsLocalAdmin() {
			return errors.New("本地管理员身份冲突，拒绝接管已有成员")
		}
		roles, err := permission.NewPermissionService(tx).MemberRoles(m)
		if err != nil {
			return err
		}
		if enabled {
			if !slices.Contains(roles, permission.SystemAdmin) {
				return errors.New("本地管理员缺少系统管理员授权")
			}
			var cred model.CoreLocalCredential
			if err := tx.Where("member_id=?", m.ID).Take(&cred).Error; err != nil {
				return err
			}
			if _, err := bcrypt.Cost([]byte(cred.PasswordHash)); err != nil {
				return errors.New("本地管理员凭据无效")
			}
		}
		if m.RealName == "常驻系统管理员" {
			if err := tx.Model(m).UpdateColumn("real_name", localAdminName).Error; err != nil {
				return err
			}
		}
		if m.Disabled != enabled {
			return nil
		}
		return recordLocalState(tx, m, roles, roles, !enabled, "本地管理员启停配置变更")
	})
}
