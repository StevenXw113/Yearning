package scheduler

import (
	"context"
	"testing"

	"Yearning-go/src/model"
	"engine/governance"
	"gorm.io/gorm"
)

func TestRecoveryState(t *testing.T) {
	for _, tc := range []struct {
		name                            string
		status                          uint
		queue, execution, attempt, want string
	}{
		{"undispatched", model.OrderStatusWaiting, "claimed", "", "", "queued"},
		{"no writes", model.OrderStatusWaiting, "claimed", "not_started", "not_started", "queued"},
		{"inconsistent claim", model.OrderStatusWaiting, "claimed", "succeeded", "", "unknown"},
		{"unknown attempt", model.OrderStatusWaiting, "claimed", "not_started", "unknown", "unknown"},
		{"lost confirmation", model.OrderStatusExecuting, "running", "", "", "unknown"},
		{"not a claim", model.OrderStatusWaiting, "running", "", "", "unknown"},
		{"cancel unconfirmed", model.OrderStatusExecuting, "cancelling", "", "", "unknown"},
		{"failed", model.OrderStatusFailed, "running", "failed", "", "done"},
		{"unconfirmed failure", model.OrderStatusFailed, "running", "unknown", "", "unknown"},
		{"finished", model.OrderStatusFinished, "running", "succeeded", "", "done"},
		{"conflicting evidence", model.OrderStatusFinished, "running", "succeeded", "unknown", "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var records []model.CoreSqlRecord
			if tc.execution != "" {
				records = []model.CoreSqlRecord{{ExecutionState: tc.execution, AttemptState: tc.attempt}}
			}
			got, reason := recoveryState(tc.status, tc.queue, records)
			if got != tc.want || reason == "" {
				t.Fatalf("got %s (%s), want %s", got, reason, tc.want)
			}
		})
	}
}

func TestStoppedQueueDoesNotScanOrClaim(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	q := New(func() *gorm.DB { t.Fatal("database accessed after cancellation"); return nil }, governance.Defaults())
	q.Run(ctx, nil)
	q.RunOne(ctx, 1, nil)
}
