package osc

import (
	"sync/atomic"
	"testing"
)

func TestCapacityLivesUntilWorkerCleanup(t *testing.T) {
	var released atomic.Int32
	c := NewCapacity(func() { released.Add(1) })
	ctx := WithCapacity(t.Context(), c)
	workerRelease := transferCapacity(ctx)
	c.ReleaseUnlessTransferred()
	if released.Load() != 0 {
		t.Fatal("start response released background task capacity")
	}
	workerRelease()
	if released.Load() != 1 {
		t.Fatal("worker cleanup did not release capacity")
	}
}

func TestFailedStartReleasesCapacity(t *testing.T) {
	var released atomic.Int32
	c := NewCapacity(func() { released.Add(1) })
	c.ReleaseUnlessTransferred()
	if released.Load() != 1 {
		t.Fatal("failed start leaked capacity")
	}
}
