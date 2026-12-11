package api

import (
	"encoding/json"
	"testing"
	"time"
)

func TestPostgresReviewHashBindsVerifiedEvidenceWhenDisplayRuleDisabled(t *testing.T) {
	finding := Finding{RuleID: "PostgresObjectResolution", Status: "PASS", Evidence: json.RawMessage(`[{"schema":"app","name":"probe","oid":123}]`)}
	record := &Record{Findings: []Finding{finding}}
	want := PostgresReviewHash([]*Record{record})
	if want == "" {
		t.Fatal("verified snapshot has no digest")
	}
	record.Findings[0].Status, record.Findings[0].Reason = "NOT_APPLICABLE", "RULE_DISABLED"
	if got := PostgresReviewHash([]*Record{record}); got != want {
		t.Fatal("display policy changed approval identity")
	}
	record.Findings[0].Evidence = nil
	if PostgresReviewHash([]*Record{record}) != "" {
		t.Fatal("missing evidence was accepted")
	}
	record.Findings[0] = finding
	record.Findings[0].Status = "UNKNOWN"
	if PostgresReviewHash([]*Record{record}) != "" {
		t.Fatal("unverified snapshot was accepted")
	}
}

func TestPostgresAuthorizationBindsContentAndTime(t *testing.T) {
	order := &Order{WorkId: "w", Sql: "UPDATE app.t SET v=1 WHERE id=1", Username: "applicant"}
	source := &DataSource{Kind: "postgres", SourceID: "s"}
	rules := &AuditRole{}
	now := time.Now().UTC()
	auth := ExecutionAuthorization{Digest: ApprovalDigest(order, source, rules), ApprovedBy: "reviewer", ApprovedAt: now, ExpiresAt: now.Add(time.Hour), ObjectsHash: "objects"}
	if err := ValidateAuthorization(order, source, rules, &auth, now); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*ExecutionAuthorization){func(a *ExecutionAuthorization) { a.ApprovedBy = " applicant " }, func(a *ExecutionAuthorization) { a.ApprovedAt = time.Time{} }, func(a *ExecutionAuthorization) { a.ExpiresAt = now }, func(a *ExecutionAuthorization) { a.ExpiresAt = now.Add(25 * time.Hour) }, func(a *ExecutionAuthorization) { a.ObjectsHash = "" }, func(a *ExecutionAuthorization) { a.Digest = "changed" }} {
		copy := auth
		change(&copy)
		if ValidateAuthorization(order, source, rules, &copy, now) == nil {
			t.Fatal("invalid approval accepted")
		}
	}
	order.Sql += ";DELETE FROM app.t"
	if ValidateAuthorization(order, source, rules, &auth, now) == nil {
		t.Fatal("changed content accepted")
	}
}

func TestPostgresRulePolicyBoundary(t *testing.T) {
	for _, input := range []string{`{"postgres":{"RuleEnabled":{"PostgresSelectStar":true,"PostgresSelectStar":false}}}`, `{"postgres":{"RuleLevel":{"PostgresSelectStar":"warn","PostgresSelectStar":"error"}}}`} {
		var cfg AuditRole
		if cfg.UnmarshalJSON([]byte(input)) == nil {
			t.Fatalf("duplicate policy key accepted: %s", input)
		}
	}
	for _, input := range []string{`{"postgres":{"RuleEnabled":{"PostgresSelectStar":false},"RuleLevel":{"PostgresSelectStar":"observe"}}}`, `{"postgres":{"RuleLevel":{"PostgresSelectStar":"warn"}}}`} {
		var cfg AuditRole
		if err := cfg.UnmarshalJSON([]byte(input)); err != nil {
			t.Fatal(err)
		}
	}
	for _, input := range []string{`{"postgres":{"RuleEnabled":{"TYPO":false}}}`, `{"postgres":{"RuleLevel":{"PG-QRY-999":"warn"}}}`, `{"postgres":{"RuleLevel":{"PostgresSelectStar":"off"}}}`, `{"postgres":{"PostgresMaxSnapshotAgeMS":-1}}`, `{"postgres":{"PostgresMaxWorkMemKB":1}}`} {
		var cfg AuditRole
		if cfg.UnmarshalJSON([]byte(input)) == nil {
			t.Fatalf("invalid policy accepted: %s", input)
		}
	}
}
