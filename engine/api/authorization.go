package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// ExecutionAuthorization is emitted by the platform's persisted approval path.
// The engine transport authenticates that caller; this is not a public bearer token.
type ExecutionAuthorization struct {
	Digest      string    `json:"digest"`
	ApprovedBy  string    `json:"approved_by"`
	ApprovedAt  time.Time `json:"approved_at"`
	ExpiresAt   time.Time `json:"expires_at"`
	ObjectsHash string    `json:"objects_hash"`
}

func ApprovalDigest(order *Order, source *DataSource, rules *AuditRole) string {
	// Bind connection identity and credentials by digest, never expose them as evidence.
	payload := struct {
		WorkID, SQL, Schema, Applicant, Delay, Purpose string
		Type                                           int32
		Source                                         *DataSource
		Rules                                          *AuditRole
	}{
		order.WorkId, order.Sql, order.DataBase, order.Username, order.Delay, order.Text, order.Type, source, rules,
	}
	b, _ := json.Marshal(payload)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func ValidateAuthorization(order *Order, source *DataSource, rules *AuditRole, auth *ExecutionAuthorization, now time.Time) error {
	if order == nil || source == nil || auth == nil || auth.Digest != ApprovalDigest(order, source, rules) || strings.TrimSpace(auth.ApprovedBy) == "" || strings.TrimSpace(auth.ApprovedBy) == strings.TrimSpace(order.Username) || auth.ApprovedAt.IsZero() || auth.ApprovedAt.After(now) || !auth.ExpiresAt.After(now) || !auth.ExpiresAt.After(auth.ApprovedAt) || auth.ExpiresAt.Sub(auth.ApprovedAt) > 24*time.Hour || auth.ObjectsHash == "" {
		id := "PostgresApprovalIntegrity"
		if source != nil && source.Kind == "hbase" {
			id = "HBaseApprovalIntegrity"
		}
		return fmt.Errorf("%s：审批内容、对象、角色、规则或有效期不匹配，必须重新审核", id)
	}
	return nil
}

func PostgresReviewHash(records []*Record) string {
	return reviewHash(records, "PostgresObjectResolution")
}
func HBaseReviewHash(records []*Record) string { return reviewHash(records, "HBaseTarget") }
func reviewHash(records []*Record, id string) string {
	var evidence []json.RawMessage
	for _, r := range records {
		if r == nil {
			continue
		}
		for _, f := range r.Findings {
			// Display policy may disable a finding after the trusted snapshot was
			// collected. Approval still binds that evidence independently of it.
			verified := f.Status == "PASS" || id == "PostgresObjectResolution" && f.Status == "NOT_APPLICABLE" && f.Reason == "RULE_DISABLED"
			if f.RuleID == id && verified && len(f.Evidence) > 0 {
				evidence = append(evidence, f.Evidence)
			}
		}
	}
	if len(evidence) == 0 {
		return ""
	}
	b, _ := json.Marshal(evidence)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
