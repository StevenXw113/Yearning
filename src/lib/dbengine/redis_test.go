package dbengine

import (
	"context"
	"testing"
)

func TestRedisInvalidDBRejectedBeforeAccess(t *testing.T) {
	for _, schema := range []string{"", "invalid", "db-1"} {
		if _, err := (redisEngine{}).ListCollections(context.Background(), nil, schema); err == nil {
			t.Errorf("schema %q must fail", schema)
		}
	}
}

func TestRedisChangeUsesSharedCommandValidation(t *testing.T) {
	for _, line := range []string{"SET k v BOGUS", "MEMORY PURGE", "LATENCY RESET", "JSON.SET k $ {}", "GET k"} {
		if err := (redisEngine{}).ValidateChange(nil, line, 1); err == nil {
			t.Errorf("not a supported change: %s", line)
		}
	}
	if err := (redisEngine{}).ValidateChange(nil, "SET k v EX 60", 1); err != nil {
		t.Fatal(err)
	}
}

func TestRedisListsRespectCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (redisEngine{}).ListDatabases(ctx, nil, false); err != context.Canceled {
		t.Fatalf("databases cancellation: %v", err)
	}
	if _, err := (redisEngine{}).ListCollections(ctx, nil, "db0"); err != context.Canceled {
		t.Fatalf("keys cancellation: %v", err)
	}
}
