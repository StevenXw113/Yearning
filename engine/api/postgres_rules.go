package api

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"strings"
)

// PostgresRules is the PostgreSQL policy namespace in both stored and wire rules.
// Zero timeouts select bounded defaults, MaxAffectRows defaults to 1000.
// Plan thresholds require instance calibration and are disabled when zero.
type PostgresRules struct {
	RuleEnabled                      map[string]bool   `json:"RuleEnabled,omitempty"`
	PostgresMaxResultRows            int               `json:"PostgresMaxResultRows"`
	PostgresMaxResultBytes           int               `json:"PostgresMaxResultBytes"`
	PostgresMaxUserConcurrency       int               `json:"PostgresMaxUserConcurrency"`
	PostgresMaxWorkMemKB             int               `json:"PostgresMaxWorkMemKB"`
	PostgresMaxTempFileKB            int               `json:"PostgresMaxTempFileKB"`
	PostgresMaxParallelWorkers       int               `json:"PostgresMaxParallelWorkers"`
	PostgresMaxTransactionMS         int               `json:"PostgresMaxTransactionMS"`
	PostgresMaxSnapshotAgeMS         int               `json:"PostgresMaxSnapshotAgeMS"`
	PostgresMaxReplicationLagBytes   int               `json:"PostgresMaxReplicationLagBytes"`
	PostgresMaxActiveSessions        int               `json:"PostgresMaxActiveSessions"`
	PostgresMaxRelationBytes         int               `json:"PostgresMaxRelationBytes"`
	PostgresMaxIntermediateBytes     int               `json:"PostgresMaxIntermediateBytes"`
	PostgresMaxJoinExpansion         int               `json:"PostgresMaxJoinExpansion"`
	PostgresMaxStatisticsAgeHours    int               `json:"PostgresMaxStatisticsAgeHours"`
	PostgresProtectedObjects         string            `json:"PostgresProtectedObjects"`
	PostgresSensitiveColumns         string            `json:"PostgresSensitiveColumns"`
	PostgresGovernanceJSON           string            `json:"PostgresGovernanceJSON"`
	PostgresCapabilityJSON           string            `json:"PostgresCapabilityJSON"`
	PostgresStatementTimeoutMS       int               `json:"PostgresStatementTimeoutMS"`
	PostgresLockTimeoutMS            int               `json:"PostgresLockTimeoutMS"`
	PostgresIdleTransactionTimeoutMS int               `json:"PostgresIdleTransactionTimeoutMS"`
	PostgresMaxAffectRows            int               `json:"PostgresMaxAffectRows"`
	PostgresMaxPlanRows              int               `json:"PostgresMaxPlanRows"`
	PostgresMaxPlanCost              int               `json:"PostgresMaxPlanCost"`
	PostgresMaxOffset                int               `json:"PostgresMaxOffset"`
	PostgresRequireConcurrentIndex   bool              `json:"PostgresRequireConcurrentIndex"`
	RuleLevel                        map[string]string `json:"RuleLevel,omitempty"`
}

//go:embed postgres_catalog.json
var PostgresRuleCatalogJSON []byte

type PostgresRuleDefinition struct {
	ID                  string `json:"id"`
	Reference           string `json:"reference"`
	Category            string `json:"category"`
	Name                string `json:"name"`
	Description         string `json:"description"`
	Condition           string `json:"condition"`
	Action              string `json:"action"`
	Evidence            string `json:"evidence"`
	DefaultLevel        string `json:"default_level"`
	RequiresDBAApproval bool   `json:"requires_dba_approval"`
}

func PostgresCatalog() []PostgresRuleDefinition {
	var rules []PostgresRuleDefinition
	if err := json.Unmarshal(PostgresRuleCatalogJSON, &rules); err != nil {
		panic(err)
	}
	return rules
}

// Runtime policy checks use the same switch and severity as audit findings.
func PostgresRuleBlocks(cfg PostgresRules, id string) bool {
	if !cfg.RuleEnabled[id] {
		return false
	}
	if level := cfg.RuleLevel[id]; level != "" {
		return level == "error"
	}
	for _, rule := range PostgresCatalog() {
		if rule.ID == id {
			return rule.DefaultLevel == "error"
		}
	}
	return false
}

type ObjectGovernance struct {
	Owner             string `json:"owner"`
	Purpose           string `json:"purpose"`
	Classification    string `json:"classification"`
	Retention         string `json:"retention"`
	RecoveryReference string `json:"recovery_reference"`
	VerificationSQL   string `json:"verification_sql"`
}

// Capability acceptance is scoped to an observed instance and execution role.
type PostgresCapability struct {
	Version      int    `json:"version"`
	SystemID     string `json:"system_id"`
	Role         string `json:"role"`
	SettingsHash string `json:"settings_hash"`
	ValidUntil   string `json:"valid_until"`
	Product      string `json:"product"`
	Cancellation bool   `json:"cancellation"`
	TempLimit    bool   `json:"temp_limit"`
	Monitoring   bool   `json:"monitoring"`
}

func DecodePostgresPolicy(text string, target any) error {
	if text == "" {
		return nil
	}
	d := json.NewDecoder(bytes.NewBufferString(text))
	d.DisallowUnknownFields()
	if err := d.Decode(target); err != nil {
		return fmt.Errorf("invalid PostgreSQL policy JSON: %w", err)
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("invalid PostgreSQL policy JSON suffix")
	}
	return nil
}

// Finding carries evidence independently of any database dialect.
type Finding struct {
	Level        string          `json:"level,omitempty"`
	Evidence     json.RawMessage `json:"evidence,omitempty"`
	EvidenceTime string          `json:"evidence_time,omitempty"`
	RuleID       string          `json:"rule_id"`
	Version      string          `json:"version"`
	Category     string          `json:"category"`
	Status       string          `json:"status"`
	Risk         string          `json:"risk"`
	Action       string          `json:"action"`
	Reason       string          `json:"reason,omitempty"`
	Message      string          `json:"message"`
	Source       string          `json:"source,omitempty"`
	Estimated    bool            `json:"estimated,omitempty"`
	Actual       *float64        `json:"actual,omitempty"`
	Threshold    *float64        `json:"threshold,omitempty"`
	Unit         string          `json:"unit,omitempty"`
}

func ValidatePostgresRules(cfg PostgresRules) error {
	if err := validateRuleNamespaceValue(reflect.ValueOf(cfg)); err != nil {
		return err
	}
	values := reflect.ValueOf(cfg)
	for i := 0; i < values.NumField(); i++ {
		if field := values.Field(i); field.Kind() == reflect.Int && field.Int() > 9007199254740991 {
			return fmt.Errorf("PostgreSQL %s exceeds the maximum supported integer 9007199254740991", values.Type().Field(i).Name)
		}
	}
	for _, n := range []int{cfg.PostgresStatementTimeoutMS, cfg.PostgresLockTimeoutMS, cfg.PostgresIdleTransactionTimeoutMS, cfg.PostgresMaxTransactionMS, cfg.PostgresMaxSnapshotAgeMS} {
		if n < 0 || n > 600000 {
			return fmt.Errorf("PostgreSQL timeout must be between 0 and 600000 ms (0 selects bounded defaults)")
		}
	}
	if cfg.PostgresMaxUserConcurrency > 1000 || cfg.PostgresMaxParallelWorkers > 64 || cfg.PostgresMaxResultRows > 1000000 || cfg.PostgresMaxResultBytes > 1<<30 || cfg.PostgresMaxWorkMemKB > 1<<20 || cfg.PostgresMaxWorkMemKB > 0 && cfg.PostgresMaxWorkMemKB < 64 {
		return fmt.Errorf("PostgreSQL query resource budget outside supported bounds")
	}
	if cfg.PostgresMaxTempFileKB > 2147483647 {
		return fmt.Errorf("PostgreSQL temp_file_limit must be between 0 and 2147483647 KiB")
	}
	var governance map[string]ObjectGovernance
	if err := DecodePostgresPolicy(cfg.PostgresGovernanceJSON, &governance); err != nil {
		return err
	}
	for key := range governance {
		if strings.TrimSpace(key) != key || strings.Count(key, ".") != 1 || strings.HasPrefix(key, ".") || strings.HasSuffix(key, ".") {
			return fmt.Errorf("PostgreSQL governance key must be schema.object")
		}
	}
	var capability PostgresCapability
	if err := DecodePostgresPolicy(cfg.PostgresCapabilityJSON, &capability); err != nil {
		return err
	}
	return nil
}
