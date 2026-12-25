package model

import (
	"engine/api"
	"strings"
)

// Zero values represent installations predating the change-risk policy.
type RiskPolicy struct {
	High     uint64 `json:"high"`
	Critical uint64 `json:"critical"`
	DBAFrom  int    `json:"dba_from"`
}

func (p RiskPolicy) Defaults() RiskPolicy {
	if p.High == 0 {
		p.High = 1000
	}
	if p.Critical == 0 {
		p.Critical = 10000
	}
	if p.DBAFrom == 0 {
		p.DBAFrom = 4
	}
	return p
}
func (p RiskPolicy) Valid() bool {
	return p.High > 0 && p.High < p.Critical && p.Critical <= 1_000_000_000 && p.DBAFrom >= 2 && p.DBAFrom <= 4
}

// ReviewRules is internal audit evidence, never returned by an order/list API.
type ChangeReview struct {
	// PostgreSQL review evidence awaiting allocation of the final work ID.
	PendingBinding *api.ExecutionAuthorization `gorm:"-" json:"-"`
	RiskLevel      int                         `gorm:"type:tinyint;not null;default:0" json:"risk_level"`
	RiskSnapshot   JSON                        `gorm:"type:json" json:"risk_snapshot"`
	ReviewRules    JSON                        `gorm:"type:json" json:"-"`
	TestExempt     bool                        `gorm:"not null;default:false" json:"test_exempt"`
}

// Never infer a test environment from display names, IDC or a missing tag.
func IsTestEnvironment(s *CoreDataSource) bool {
	return s != nil && !s.IsProduction && strings.EqualFold(strings.TrimSpace(s.EnvironmentTag), "test")
}

func TestChangeExempt(s *CoreDataSource) bool {
	return IsTestEnvironment(s) && !ProductionAuditRequired(s)
}
