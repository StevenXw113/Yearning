package audit

import (
	"context"
	"engine/api"
	"errors"
	"fmt"
	"strings"
	"testing"

	"Yearning-go/src/model"
	"gorm.io/gorm"
)

func TestCrossEngineDBAExecutionGates(t *testing.T) {
	for _, tc := range []struct {
		kind int
		sql  string
	}{
		{0, "DROP TABLE fixture"},
		{model.DBTypePostgreSQL, "TRUNCATE TABLE fixture"},
		{model.DBTypeDoris, "ALTER TABLE fixture DROP COLUMN payload"},
		{model.DBTypeMongoDB, `{"drop":"fixture"}`},
		{model.DBTypeRedis, "RENAME fixture renamed"},
	} {
		for _, status := range []string{"legacy", "pending", "rejected", "incomplete", "approved"} {
			t.Run(fmt.Sprintf("%d/%s", tc.kind, status), func(t *testing.T) {
				calls := 0
				store := executionHarness(t, tc.kind, executionRPC(func(_ context.Context, req *api.ExecRequest) (*api.ExecReply, error) {
					calls++
					if req.DBAApproval == nil || !req.DBAApproval.Approved || req.DBAApproval.Approver != "dba" || req.DBAApproval.Reason != "reviewed fixture" {
						t.Fatalf("missing forwarded evidence: %+v", req.DBAApproval)
					}
					return nil, errors.New("fixture engine reached")
				}))
				store.order.SQL = tc.sql
				authorizeExecutionFixture(t, store)
				if status != "legacy" {
					store.order.RequiresDBAApproval = true
					store.order.DBAApprovalStatus = status
				}
				if status == "incomplete" {
					store.order.DBAApprovalStatus = "approved"
				}
				if status == "approved" {
					store.order.DBAApprover = "dba"
					store.order.DBAApprovalReason = "reviewed fixture"
				}
				_, err := ExecuteWorkOrder(&store.order, "test actor")
				if err == nil {
					t.Fatal("expected pending gate or fixture engine error")
				}
				want := 0
				if status == "approved" {
					want = 1
				}
				if calls != want {
					t.Fatalf("dispatches=%d want=%d err=%v", calls, want, err)
				}
				if status == "legacy" || status == "incomplete" {
					if !store.order.RequiresDBAApproval || store.order.DBAApprovalStatus != "pending" {
						t.Fatalf("legacy/incomplete not repairable: %+v", store.order)
					}
				}
			})
		}
	}
}

func TestClaimLegacyRiskRemainsWaitingForApproval(t *testing.T) {
	store := executionHarness(t, 0, nil)
	store.order.SQL = "DROP TABLE fixture"
	if claimExecution(t.Context(), &store.order, model.OrderStatusWaiting) {
		t.Fatal("legacy risk claimed execution")
	}
	if store.order.Status != model.OrderStatusWaiting || !store.order.RequiresDBAApproval || store.order.DBAApprovalStatus != "pending" {
		t.Fatalf("pending order became stuck: %+v", store.order)
	}
}

func TestDBARecheckFailureBlocksDispatch(t *testing.T) {
	store := executionHarness(t, model.DBTypeMongoDB, nil)
	store.order.SQL = "not JSON"
	if _, err := ExecuteWorkOrder(&store.order, "tester"); err == nil || !strings.Contains(err.Error(), "DBA") {
		t.Fatalf("invalid command bypassed recheck: %v", err)
	}
}

func TestDBARequirementStorageFailuresBlockBeforeClaim(t *testing.T) {
	for _, stage := range []string{"source read", "requirement save", "requirement race"} {
		t.Run(stage, func(t *testing.T) {
			calls := 0
			store := executionHarness(t, 0, executionRPC(func(context.Context, *api.ExecRequest) (*api.ExecReply, error) { calls++; return nil, nil }))
			store.order.SQL = "DROP TABLE fixture"
			if stage == "source read" {
				store.failRead = true
			} else {
				if err := workOrderDB().Callback().Update().Replace("gorm:update", func(tx *gorm.DB) {
					if stage == "requirement save" {
						tx.AddError(errors.New("approval storage unavailable"))
					}
				}); err != nil {
					t.Fatal(err)
				}
			}
			if claimExecution(t.Context(), &store.order, model.OrderStatusWaiting) {
				t.Fatal("claim survived unavailable baseline")
			}
			if _, err := ExecuteWorkOrder(&store.order, "tester"); err == nil {
				t.Fatal("dispatch survived unavailable baseline")
			}
			if calls != 0 || store.order.Status != model.OrderStatusWaiting {
				t.Fatalf("failed baseline changed execution: calls=%d status=%d", calls, store.order.Status)
			}
		})
	}
}

func TestDBAApprovalAndHistoryCommitTogether(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprint(fail), func(t *testing.T) {
			store := executionHarness(t, 0, nil)
			store.order.RequiresDBAApproval = true
			store.order.DBAApprovalStatus = "pending"
			store.failHistory = fail
			order := store.order
			err := saveDBAApproval(workOrderDB(), &order, "approve", "dba", "reviewed fixture", "2026-12-01 09:00:00", nil)
			if (err != nil) != fail {
				t.Fatalf("approval transaction error=%v failHistory=%v", err, fail)
			}
			if fail {
				if store.order.DBAApprovalStatus != "pending" || store.order.DBAApprover != "" {
					t.Fatal("approval survived missing audit history")
				}
			} else if !dbaApprovalSatisfied(&store.order) {
				t.Fatal("complete recorded approval not usable")
			}
		})
	}
}

func TestTestExemptionRecheckedBeforeExecution(t *testing.T) {
	order := &model.CoreSqlOrder{SQL: "UPDATE t SET x=1 WHERE id=2", Delay: "manual", ChangeReview: model.ChangeReview{TestExempt: true}}
	src := &model.CoreDataSource{EnvironmentTag: "test"}
	if err := syncDBARequirement(order, src); err != nil {
		t.Fatal(err)
	}
	order.Delay = "none"
	if err := syncDBARequirement(order, src); err != nil {
		t.Fatal(err)
	}
	src.EnvironmentTag = "production"
	if err := syncDBARequirement(order, src); err == nil {
		t.Fatal("stale test exemption allowed")
	}
}
