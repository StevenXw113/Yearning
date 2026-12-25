package audit

import (
	"Yearning-go/src/model"
	"testing"
	"time"
)

func TestProductionEvidenceBindsContentAndParticipants(t *testing.T) {
	o := model.CoreSqlOrder{WorkId: "W", Username: "submit", ProductionApprover: "architect", SQLPreparedBy: "editor", SourceRevision: "revision", SQL: "UPDATE t SET v=1", ApprovedUntil: 100}
	o.ApprovedDigest = approvedDigest(&o)
	if !productionEvidence(&o, "executor", 99) || productionEvidence(&o, "executor", 100) {
		t.Fatal("invalid execution window")
	}
	for _, user := range []string{"", "submit", "editor", "architect", "DelayScheduler", "AutoTask Robot", "Production Workflow"} {
		if productionEvidence(&o, user, 99) {
			t.Fatalf("allowed %q", user)
		}
	}
	for _, change := range []func(*model.CoreSqlOrder){func(c *model.CoreSqlOrder) { c.SQL += " changed" }, func(c *model.CoreSqlOrder) { c.SourceRevision = "other" }, func(c *model.CoreSqlOrder) { c.ProductionApprover = "another" }, func(c *model.CoreSqlOrder) { c.ApprovedUntil++ }, func(c *model.CoreSqlOrder) { c.TxMode++ }, func(c *model.CoreSqlOrder) { c.Delay = "manual" }} {
		c := o
		change(&c)
		if productionEvidence(&c, "executor", 99) {
			t.Fatal("reused stale evidence")
		}
	}
}

func TestOperationsExecutionWindow(t *testing.T) {
	now := time.Date(2026, 1, 5, 10, 0, 0, 0, time.Local)
	o := model.CoreSqlOrder{WorkId: "w", Delay: "manual", ProductionApprover: "reviewer", Username: "author", ApprovedUntil: now.Add(24 * time.Hour).Unix()}
	o.ApprovedDigest = approvedDigest(&o)
	for _, raw := range []string{"", now.Add(time.Minute).UTC().Format(time.RFC3339), now.Add(24*time.Hour - time.Minute).Format(queueMinute)} {
		after, err := executionTime(raw)
		if err != nil || validateProductionSchedule(&o, "ops", after, now) != nil {
			t.Fatalf("rejected valid plan %q", raw)
		}
	}
	for _, raw := range []string{"none", "manual", " ", "invalid", "2026-01-05 10:10:50", now.Add(-time.Minute).Format(queueMinute), now.Format(queueMinute), now.Add(24 * time.Hour).Format(queueMinute), now.Add(25 * time.Hour).Format(queueMinute)} {
		after, err := executionTime(raw)
		if err == nil && validateProductionSchedule(&o, "ops", after, now) == nil {
			t.Fatalf("accepted invalid plan %q", raw)
		}
	}
	o.Delay = "none"
	o.ApprovedDigest = approvedDigest(&o)
	if validateProductionSchedule(&o, "ops", "", now) == nil {
		t.Fatal("accepted legacy automatic approval")
	}
}
