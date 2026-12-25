package model

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"gorm.io/gorm"
	"time"
)

const LocalAdminUsername = "local_admin"
const LocalAdminSubject = "local:local_admin"

func (m *CoreMember) IsLocalAdmin() bool {
	return m.Username == LocalAdminUsername && m.Subject == LocalAdminSubject && m.SSOUserID == ""
}

// Local credentials are never selected by member or directory queries.
type CoreLocalCredential struct {
	MemberID     uint      `gorm:"primaryKey;autoIncrement:false" json:"-"`
	PasswordHash string    `gorm:"size:60;not null" json:"-"`
	UpdatedAt    time.Time `json:"-"`
}

// Username is an immutable, scoped actor key for orders and audit records, not a login name.
type CoreMember struct {
	RetiredAt      gorm.DeletedAt `json:"-"`
	ID             uint           `gorm:"primaryKey" json:"id"`
	Username       string         `gorm:"size:50;not null;uniqueIndex" json:"username"`
	Subject        string         `gorm:"size:64;uniqueIndex;default:null" json:"-"`
	SSOUserID      string         `gorm:"column:sso_user_id;size:255" json:"sso_user_id"`
	LoginName      string         `gorm:"size:128" json:"login_name"`
	RealName       string         `gorm:"size:128" json:"real_name"`
	Department     string         `gorm:"size:128" json:"department"`
	Email          string         `gorm:"size:254" json:"email"`
	Disabled       bool           `gorm:"not null;default:false" json:"-"`
	RoleVersion    uint           `gorm:"not null;default:0" json:"-"`
	SessionVersion uint           `gorm:"not null;default:0" json:"-"`
	LastLoginAt    *time.Time     `json:"last_login_at"`
}

// Only additional roles are persisted. Every account has tester by definition.
type CoreMemberRole struct {
	MemberID uint   `gorm:"primaryKey;autoIncrement:false"`
	Role     string `gorm:"primaryKey;size:24;index"`
}

type CoreMemberRoleEvent struct {
	ID        uint
	MemberID  uint   `gorm:"index"`
	Reason    string `gorm:"size:256"`
	Actor     string `gorm:"size:50"`
	Before    JSON   `gorm:"type:json"`
	After     JSON   `gorm:"type:json"`
	CreatedAt time.Time
}

// Never expose the digest or connection material to the browser. Rule severity
// changes do not retarget an existing test job.
func SourceRevision(s *CoreDataSource) string {
	if s == nil {
		return ""
	}
	ruleID := s.RuleId
	if TestChangeExempt(s) {
		ruleID = 0
	}
	fields := []any{s.ID, s.SourceId, s.DBType, s.IP, s.Port, s.Username, s.Password, s.Connection, s.AuthDatabase, s.CAFile, s.Cert, s.KeyFile, s.EnvironmentTag, s.IsProduction, s.IsQuery, s.FlowID, ruleID, s.ExcludeDbList, s.InsulateWordList}
	if ProtectedSource(s) && s.IsQuery != 1 {
		fields = append(fields, "fixed-roles-v1")
	}
	b, err := json.Marshal(fields)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))
}
