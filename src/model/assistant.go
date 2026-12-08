package model

import "time"

type AssistantSession struct {
	ID           string    `gorm:"type:varchar(36);primaryKey" json:"id"`
	Username     string    `gorm:"type:varchar(50);not null;index" json:"-"`
	Title        string    `gorm:"type:varchar(100);not null" json:"title"`
	Rounds       uint      `gorm:"not null;default:0" json:"rounds"`
	ContextStart uint64    `gorm:"not null;default:0" json:"-"`
	ActiveRunID  string    `gorm:"type:varchar(36);not null;default:''" json:"-"`
	LeaseUntil   time.Time `json:"-"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
	ExpiresAt    time.Time `gorm:"index" json:"expires_at"`
}

type AssistantMessage struct {
	ID        uint64    `gorm:"primaryKey" json:"id"`
	SessionID string    `gorm:"type:varchar(36);not null;index" json:"-"`
	Role      string    `gorm:"type:varchar(16);not null" json:"role"`
	Cipher    []byte    `gorm:"type:longblob;not null" json:"-"`
	CreatedAt time.Time `json:"created_at"`
}

type AssistantDraft struct {
	ID              string    `gorm:"type:varchar(36);primaryKey" json:"id"`
	SessionID       string    `gorm:"type:varchar(36);not null;index" json:"-"`
	Revision        uint      `gorm:"primaryKey;autoIncrement:false" json:"revision"`
	SQLHMAC         string    `gorm:"type:varchar(64);not null" json:"sql_hmac"`
	Cipher          []byte    `gorm:"type:longblob;not null" json:"-"`
	SubmittedWorkID string    `gorm:"type:varchar(50);not null;default:''" json:"submitted_work_id,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
}

type AssistantSubmission struct {
	ID          string `gorm:"type:varchar(64);primaryKey"`
	SessionID   string `gorm:"type:varchar(36);index;not null"`
	RequestHMAC string `gorm:"type:varchar(64);not null"`
	WorkID      string `gorm:"type:varchar(50);not null"`
	CreatedAt   time.Time
}

type AssistantContextSummary struct {
	ID               uint64 `gorm:"primaryKey"`
	SessionID        string `gorm:"type:varchar(36);not null;index"`
	ThroughMessageID uint64
	Cipher           []byte `gorm:"type:longblob;not null"`
	CreatedAt        time.Time
}
