package audit

import (
	"context"
	"engine/api"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"Yearning-go/src/model"
)

func TestOSCStructuredEvidenceCannotFallbackToMySQLEngine(t *testing.T) {
	for _, state := range []string{"unknown", "partial", "succeeded", "failed", "unrecognized"} {
		for _, field := range []string{"command", "attempt"} {
			t.Run(state+"/"+field, func(t *testing.T) {
				var calls atomic.Int64
				store := executionHarness(t, 0, executionRPC(func(context.Context, *api.ExecRequest) (*api.ExecReply, error) {
					calls.Add(1)
					return nil, errors.New("must not dispatch")
				}))
				store.order.Status = model.OrderStatusFailed
				record := model.CoreSqlRecord{ID: 1, WorkId: store.order.WorkId, SQL: store.order.SQL, State: "unknown"}
				if field == "command" {
					record.ExecutionState = state
				} else {
					record.AttemptState = state
				}
				store.records = []model.CoreSqlRecord{record}
				for _, skip := range []bool{false, true} {
					if _, err := retryExecutionSQL(workOrderDB(), &store.order, skip); err == nil {
						t.Errorf("OSC evidence permitted MySQL retry/skip: skip=%t", skip)
					}
				}
				var wg sync.WaitGroup
				order := store.order
				for range 16 {
					wg.Go(func() {
						copy := order
						if _, err := ExecuteWorkOrder(&copy, "AutoTask Robot"); err == nil {
							t.Error("OSC fallback reported success")
						}
					})
				}
				wg.Wait()
				if calls.Load() != 0 {
					t.Errorf("OSC evidence reached ordinary MySQL engine %d times", calls.Load())
				}
			})
		}
	}
}

func TestOSCGuardRejectsLegacyMySQLPrefixRetry(t *testing.T) {
	store := executionHarness(t, 0, nil)
	store.order.SQL = "UPDATE t SET id=1; UPDATE t SET id=2;"
	store.records = []model.CoreSqlRecord{{SQL: "UPDATE t SET id=1", State: "已执行"}}
	if _, err := retryExecutionSQL(workOrderDB(), &store.order, false); err == nil {
		t.Fatal("legacy SQL text evidence allowed partial replay")
	}
}
