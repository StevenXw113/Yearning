package engine_test

import (
	"testing"

	"Yearning-go/src/engine"
)

func TestCheckExecutionRetry(t *testing.T) {
	for _, tt := range []struct {
		name    string
		states  []string
		allowed bool
	}{
		{name: "no recorded evidence"},
		{name: "all explicitly not started", states: []string{"not_started", "not_started"}, allowed: true},
		{name: "legacy record", states: []string{""}},
		{name: "unknown", states: []string{"not_started", "unknown"}},
		{name: "partial", states: []string{"partial"}},
		{name: "failed may have written", states: []string{"failed"}},
		{name: "already succeeded", states: []string{"succeeded"}},
		{name: "unsupported state", states: []string{"new_state"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := engine.CheckExecutionRetry(tt.states)
			if (err == nil) != tt.allowed {
				t.Fatalf("CheckExecutionRetry(%v) error = %v, allowed = %v", tt.states, err, tt.allowed)
			}
		})
	}
}
