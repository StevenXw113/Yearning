package api

import (
	"testing"
	"time"
)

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
