package emetrics

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var testSequence atomic.Int64

func TestDurationMaxHasGaugeMetadata(t *testing.T) {
	out := Render()
	if !strings.Contains(out, "# HELP engine_rpc_duration_seconds_max ") || !strings.Contains(out, "# TYPE engine_rpc_duration_seconds_max gauge\n") {
		t.Fatal("standalone max duration gauge missing HELP/TYPE")
	}
}

func TestObserveRPCConcurrentFirstUse(t *testing.T) {
	const requests = 128
	for round := 0; round < 20; round++ {
		method := fmt.Sprintf("concurrent-test-%d", testSequence.Add(1))
		start := make(chan struct{})
		var workers sync.WaitGroup
		for range requests {
			workers.Go(func() {
				<-start
				ObserveRPC(method, time.Millisecond, false)
			})
		}
		close(start)
		workers.Wait()
		v, ok := rpcTotal.Load(method + "\x00error")
		if !ok || v.(*atomic.Int64).Load() != requests {
			t.Fatalf("round %d: first concurrent requests lost metric increments", round)
		}
	}
}
