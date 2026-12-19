package audit

import (
	"Yearning-go/src/scheduler"
	"context"
	"engine/api"
	"engine/governance"
	"testing"
	"time"

	"Yearning-go/src/model"
)

func TestAdmissionRechecksPermissionBeforeClaimAndDispatch(t *testing.T) {
	dispatched := false
	store := executionHarness(t, model.DBTypeRedis, executionRPC(func(context.Context, *api.ExecRequest) (*api.ExecReply, error) { dispatched = true; return nil, nil }))
	workOrderPermission = func(string, string) bool { return false }
	_, err := executeAdmittedOrder(t.Context(), &store.order, "revoked-user", 0, model.OrderStatusWaiting)
	if err == nil || dispatched || store.order.Status != model.OrderStatusWaiting || len(store.records) != 0 {
		t.Fatal("revoked permission claimed or dispatched order")
	}
	release, err := orders.Admit(t.Context(), &store.order, "next")
	if err != nil {
		t.Fatal("permission failure leaked reservation")
	}
	release()
}

func TestWaitingForCapacityDoesNotClaimOrder(t *testing.T) {
	store := executionHarness(t, model.DBTypeRedis, nil)
	c := governance.Defaults()
	c.WaitMillis = 10
	previous := orders
	orders = newRuntime(t.Context(), c)
	t.Cleanup(func() { orders = previous })
	release, err := orders.Admit(t.Context(), &store.order, "first")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	other := store.order
	other.WorkId = "second"
	_, err = executeAdmittedOrder(t.Context(), &other, "second", 0, model.OrderStatusWaiting)
	if err == nil || store.order.Status != model.OrderStatusWaiting || len(store.records) != 0 {
		t.Fatal("queue timeout changed execution state")
	}
	release()
	release()
}

func TestQueueDrainsAndRecoversInterruptedClaim(t *testing.T) {
	store := executionHarness(t, model.DBTypeRedis, nil)
	store.order.QueueState = "queued"
	store.order.QueueHash = scheduler.Fingerprint(&store.order)
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	waiting, finish, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		orders.Run(ctx, func(ctx context.Context, _ *model.CoreSqlOrder) (bool, error) {
			stop()
			<-ctx.Done()
			close(waiting)
			<-finish
			return false, ctx.Err()
		})
	}()
	select {
	case <-waiting:
	case <-time.After(3 * time.Second):
		t.Fatal("no worker")
	}
	select {
	case <-done:
		t.Fatal("queue returned before worker")
	default:
	}
	close(finish)
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("queue failed to drain")
	}
	if store.order.QueueState != "claimed" || store.order.QueueOwner == "" {
		t.Fatal("lost interrupted claim")
	}
	if err := orders.Recover(t.Context()); err != nil || store.order.QueueState != "queued" || store.order.QueueOwner != "" {
		t.Fatalf("recovery: %s %v", store.order.QueueState, err)
	}
}
