package model

import "time"

type FlowKind string

const (
	FlowChangeReview FlowKind = "change_review"
	FlowQueryAccess  FlowKind = "query_access"
)

type ApprovalStep struct {
	Name      string   `json:"name"`
	Approvers []string `json:"approvers"`
}

type FlowStage struct {
	Name          string         `json:"name"`
	SourceID      string         `json:"source_id"`
	Database      string         `json:"database"`
	RuleID        uint           `json:"rule_id"`
	ApprovalSteps []ApprovalStep `json:"approval_steps"`
	Executors     []string       `json:"executors"`
}

type FlowDefinition struct {
	Name        string      `json:"name"`
	Description string      `json:"description"`
	Kind        FlowKind    `json:"kind"`
	Enabled     bool        `json:"enabled"`
	Members     []string    `json:"members"`
	Stages      []FlowStage `json:"stages"`
}

// V4Flow definitions are independent of CoreDataSource.FlowID and legacy grants.
type V4Flow struct {
	ID         uint      `gorm:"primaryKey" json:"id"`
	Version    uint      `gorm:"not null" json:"version"`
	Kind       FlowKind  `gorm:"type:varchar(24);not null;index" json:"kind"`
	Enabled    bool      `gorm:"not null" json:"enabled"`
	Archived   bool      `gorm:"not null;default:false;index" json:"-"`
	Definition JSON      `gorm:"type:json;not null" json:"-"`
	CreatedBy  string    `gorm:"type:varchar(50);not null" json:"created_by"`
	UpdatedBy  string    `gorm:"type:varchar(50);not null" json:"updated_by"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

func (V4Flow) TableName() string { return "v4_flows" }

// CanSubmit distinguishes explicit members from approval/execution participants.
type V4FlowMember struct {
	ID        uint   `gorm:"primaryKey"`
	FlowID    uint   `gorm:"not null;uniqueIndex:idx_v4_flow_member,priority:1"`
	Username  string `gorm:"type:varchar(50);not null;uniqueIndex:idx_v4_flow_member,priority:2;index"`
	CanSubmit bool   `gorm:"not null"`
}

func (V4FlowMember) TableName() string { return "v4_flow_members" }

// V4FlowSnapshot is insert-only. Runtime status belongs to V4FlowRun.
type V4FlowSnapshot struct {
	ID        string    `gorm:"type:varchar(36);primaryKey" json:"id"`
	FlowID    uint      `gorm:"not null;index" json:"flow_id"`
	Version   uint      `gorm:"not null" json:"flow_version"`
	Submitter string    `gorm:"type:varchar(50);not null;index" json:"submitter"`
	Kind      FlowKind  `gorm:"type:varchar(24);not null" json:"kind"`
	SQLHash   string    `gorm:"type:varchar(64);not null" json:"sql_hash"`
	Purpose   string    `gorm:"type:text;not null" json:"purpose"`
	Document  JSON      `gorm:"type:json;not null" json:"document"`
	CreatedAt time.Time `json:"created_at"`
}

func (V4FlowSnapshot) TableName() string { return "v4_flow_snapshots" }

type FlowRunStatus string

const (
	RunApprovalPending  FlowRunStatus = "stage_approval_pending"
	RunExecutionPending FlowRunStatus = "stage_execution_pending"
	RunExecuting        FlowRunStatus = "stage_executing"
	RunCompleted        FlowRunStatus = "completed"
	RunRejected         FlowRunStatus = "rejected"
	RunExecutionFailed  FlowRunStatus = "execution_failed"
	RunResultUnknown    FlowRunStatus = "result_unknown"
	RunGrantApproved    FlowRunStatus = "grant_approved"
)

type V4FlowRun struct {
	ID           string        `gorm:"type:varchar(36);primaryKey" json:"id"`
	Status       FlowRunStatus `gorm:"type:varchar(32);not null;index" json:"status"`
	Stage        int           `gorm:"not null" json:"stage"`
	ApprovalStep int           `gorm:"not null" json:"approval_step"`
	Version      uint          `gorm:"not null" json:"version"`
	ExecutionID  string        `gorm:"type:varchar(36);not null;default:''" json:"execution_id,omitempty"`
	UpdatedAt    time.Time     `json:"updated_at"`
}

func (V4FlowRun) TableName() string { return "v4_flow_runs" }

type V4RunParticipant struct {
	ID       uint   `gorm:"primaryKey"`
	RunID    string `gorm:"type:varchar(36);not null;uniqueIndex:idx_v4_run_user,priority:1"`
	Username string `gorm:"type:varchar(50);not null;uniqueIndex:idx_v4_run_user,priority:2;index"`
}

func (V4RunParticipant) TableName() string { return "v4_run_participants" }

type V4FlowEvent struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	RunID     string    `gorm:"type:varchar(36);not null;index;uniqueIndex:idx_v4_run_event,priority:1" json:"run_id"`
	Version   uint      `gorm:"not null;uniqueIndex:idx_v4_run_event,priority:2" json:"version"`
	Actor     string    `gorm:"type:varchar(50);not null" json:"actor"`
	Action    string    `gorm:"type:varchar(32);not null" json:"action"`
	Stage     int       `gorm:"not null" json:"stage"`
	Step      int       `gorm:"not null" json:"step"`
	Reason    string    `gorm:"type:text;not null" json:"reason"`
	CreatedAt time.Time `json:"created_at"`
}

func (V4FlowEvent) TableName() string { return "v4_flow_events" }

// V4QueryGrant records an approved access request; v2 query code never consumes it.
type V4QueryGrant struct {
	ID             string     `gorm:"type:varchar(36);primaryKey" json:"id"`
	RunID          string     `gorm:"type:varchar(36);not null;uniqueIndex" json:"run_id"`
	Username       string     `gorm:"type:varchar(50);not null;index" json:"username"`
	SourceID       string     `gorm:"type:varchar(200);not null;index" json:"source_id"`
	Database       string     `gorm:"type:varchar(200);not null" json:"database"`
	SourceIdentity string     `gorm:"type:varchar(64);not null" json:"source_identity"`
	ExpiresAt      time.Time  `gorm:"not null;index" json:"expires_at"`
	RevokedAt      *time.Time `json:"revoked_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
}

func (V4QueryGrant) TableName() string { return "v4_query_grants" }

// V4GovernanceEvent is the append-only audit ledger for management changes.
type V4GovernanceEvent struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Actor     string    `gorm:"type:varchar(50);not null;index" json:"actor"`
	Action    string    `gorm:"type:varchar(32);not null" json:"action"`
	Target    string    `gorm:"type:varchar(200);not null;index" json:"target"`
	Before    JSON      `gorm:"type:json" json:"before"`
	After     JSON      `gorm:"type:json" json:"after"`
	CreatedAt time.Time `json:"created_at"`
}

func (V4GovernanceEvent) TableName() string { return "v4_governance_events" }
