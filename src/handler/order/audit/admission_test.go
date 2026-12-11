package audit

import (
	"context"
	"engine/api"
	"engine/governance"
	"testing"

	"Yearning-go/src/model"
)

func TestAdmissionRechecksPermissionBeforeClaimAndDispatch(t *testing.T) {
	dispatched := false
	store := executionHarness(t, model.DBTypeRedis, executionRPC(func(context.Context, *api.ExecRequest) (*api.ExecReply, error) { dispatched = true; return nil, nil }))
	workOrderPermission = func(string, string) bool { return false }
	_, err := ExecuteAdmittedOrder(&store.order, "revoked-user", 0, model.OrderStatusWaiting)
	if err == nil || dispatched || store.order.Status != model.OrderStatusWaiting || len(store.records) != 0 {
		t.Fatal("revoked permission claimed or dispatched order")
	}
	if _, held := orderCapacity.Load(store.order.WorkId); held {
		t.Fatal("permission failure leaked reservation")
	}
}

func TestWaitingForCapacityDoesNotClaimOrder(t *testing.T) {
	store := executionHarness(t, model.DBTypeRedis, nil)
	c := governance.Defaults()
	c.WaitMillis = 10
	previous := orderAdmission
	orderAdmission = governance.New(c)
	t.Cleanup(func() { orderAdmission = previous })
	release, err := admitOrder(&store.order, "first")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	other := store.order
	other.WorkId = "second"
	_, err = ExecuteAdmittedOrder(&other, "second", 0, model.OrderStatusWaiting)
	if err == nil || store.order.Status != model.OrderStatusWaiting || len(store.records) != 0 {
		t.Fatal("queue timeout changed execution state")
	}
	release()
	release()
}
