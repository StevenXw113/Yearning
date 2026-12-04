package audit

import (
	"bytes"
	"context"
	"engine/api"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"Yearning-go/src/lib/metrics"
	"Yearning-go/src/model"
)

func TestExecuteWorkOrderLogsSafeOutcomes(t *testing.T) {
	for _, scenario := range []string{"success", "transport failure", "persistence failure"} {
		t.Run(scenario, func(t *testing.T) {
			var output bytes.Buffer
			previous := slog.Default()
			slog.SetDefault(slog.New(slog.NewJSONHandler(&output, nil)))
			t.Cleanup(func() { slog.SetDefault(previous) })
			store := executionHarness(t, model.DBTypeMongoDB, executionRPC(func(context.Context, *api.ExecRequest) (*api.ExecReply, error) {
				if scenario == "transport failure" {
					return nil, errors.New("password=SECRET token=TOKEN")
				}
				return &api.ExecReply{Ok: true, ExecutionState: "succeeded", Records: []*api.Record{{Sql: "SECRET SQL", ExecutionState: "succeeded"}}}, nil
			}))
			store.order.SQL = `{"insert":"fixture","documents":[{"value":"SECRET"}]}`
			store.failResults = scenario == "persistence failure"
			result := "success"
			if scenario != "success" {
				result = "failed"
			}
			before := metrics.OrdersTotal.With("dml", result).Value()
			persistenceBefore := metrics.AuditPersistenceFailuresTotal.Value()
			_, err := ExecuteWorkOrder(&store.order, "tester")
			if (err == nil) != (scenario == "success") {
				t.Fatalf("unexpected execution result: %v", err)
			}
			got := output.String()
			for _, event := range []string{"order_execution_started", "order_execution_completed", "order_id", "source_id", "duration_ms"} {
				if !strings.Contains(got, event) {
					t.Errorf("missing safe execution event %s", event)
				}
			}
			for _, private := range []string{"SECRET", "TOKEN", "password", "documents"} {
				if strings.Contains(got, private) {
					t.Errorf("execution data leaked: %s", private)
				}
			}
			if got := metrics.OrdersTotal.With("dml", result).Value() - before; got != 1 {
				t.Errorf("execution outcome missing from metrics: %d", got)
			}
			wantPersistence := int64(0)
			if scenario == "persistence failure" {
				wantPersistence = 1
			}
			if got := metrics.AuditPersistenceFailuresTotal.Value() - persistenceBefore; got != wantPersistence {
				t.Errorf("persistence failure count=%d want=%d", got, wantPersistence)
			}
		})
	}
}
