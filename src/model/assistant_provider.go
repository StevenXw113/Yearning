package model

import "time"

// Prices use micro currency units per million tokens. Keeping money integral
// makes reservations and concurrent budget checks reproducible.
type AssistantPrice struct {
	EffectiveDate     string `json:"effective_date"`
	Timezone          string `json:"timezone"`
	StartMinute       int    `json:"start_minute"`
	EndMinute         int    `json:"end_minute"`
	Currency          string `json:"currency"`
	InputMicros       int64  `json:"input_micros"`
	OutputMicros      int64  `json:"output_micros"`
	CachedInputMicros int64  `json:"cached_input_micros"`
	CacheWriteMicros  int64  `json:"cache_write_micros"`
}

type AssistantProvider struct {
	ID                string           `gorm:"primaryKey;size:36" json:"id"`
	Name              string           `gorm:"size:100;uniqueIndex" json:"name"`
	BaseURL           string           `gorm:"size:1000" json:"base_url"`
	Model             string           `gorm:"size:200" json:"model"`
	Profile           string           `gorm:"size:16" json:"profile"`
	Enabled           bool             `json:"enabled"`
	SelectionPriority int              `json:"selection_priority"`
	Temperature       float64          `json:"temperature"`
	MaxTokens         int              `json:"max_tokens"`
	ReasoningEffort   string           `gorm:"size:16" json:"reasoning_effort"`
	KeyCipher         []byte           `gorm:"type:blob" json:"-"`
	Prices            []AssistantPrice `gorm:"serializer:json;type:json" json:"prices"`
	Revision          uint64           `json:"revision"`
	PlanHash          string           `gorm:"size:64" json:"plan_hash"`
	UpdatedAt         time.Time        `json:"updated_at"`
}

type AssistantBudget struct {
	ID               uint   `gorm:"primaryKey" json:"-"`
	Revision         uint64 `json:"revision"`
	Currency         string `gorm:"size:3" json:"currency"`
	DailyLimitMicros int64  `json:"daily_limit_micros"`
	WarningPercent   int    `json:"warning_percent"`
	Enforced         bool   `json:"enforced"`
	Timezone         string `gorm:"size:64" json:"timezone"`
	USDToCNYMicros   int64  `json:"usd_to_cny_micros"`
}

type AssistantBudgetDay struct {
	Day              string    `gorm:"primaryKey;size:128" json:"day"`
	SpentMicros      int64     `json:"spent_micros"`
	ReservedMicros   int64     `json:"reserved_micros"`
	WarningTriggered bool      `json:"warning_triggered"`
	UpdatedAt        time.Time `json:"updated_at"`
}

type AssistantUsage struct {
	ID                    string         `gorm:"primaryKey;size:36" json:"id"`
	ProviderID            string         `gorm:"size:36;index" json:"provider_id"`
	Day                   string         `gorm:"size:128;index" json:"day"`
	Status                string         `gorm:"size:24;index" json:"status"`
	ReservedMicros        int64          `json:"reserved_micros"`
	CostMicros            int64          `json:"cost_micros"`
	InputTokens           int64          `json:"input_tokens"`
	OutputTokens          int64          `json:"output_tokens"`
	CachedTokens          int64          `json:"cached_tokens"`
	CacheWriteTokens      int64          `json:"cache_write_tokens"`
	BudgetRevision        uint64         `json:"budget_revision"`
	Price                 AssistantPrice `gorm:"serializer:json;type:json" json:"price"`
	Currency              string         `gorm:"size:3" json:"currency"`
	USDToCNYMicros        int64          `json:"usd_to_cny_micros"`
	CreatedAt             time.Time      `json:"created_at"`
	UpdatedAt             time.Time      `json:"updated_at"`
	ReconciledBy          string         `gorm:"size:100" json:"reconciled_by,omitempty"`
	ReconciledAt          *time.Time     `json:"reconciled_at,omitempty"`
	ReconcileReasonCipher []byte         `gorm:"type:blob" json:"-"`
}
