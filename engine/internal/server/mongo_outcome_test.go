package server

import (
	"engine/mongodb"
	"errors"
	"testing"
)

func TestMongoOutcomePreservesKnownPartialCount(t *testing.T) {
	rep := mongoExecutionReply("{}", "app", mongodb.Outcome{State: mongodb.StatePartial, Affected: 3, AffectedKnown: true, Rollback: []string{"unsafe"}}, errors.New("batch failed"))
	if rep.Ok || rep.ExecutionState != "partial" || rep.Affected != 3 || !rep.AffectedKnown || rep.AffectUnit != "document" || len(rep.Rollback) != 0 || rep.RecoveryPlan != "" {
		t.Fatalf("%+v", rep)
	}
	if len(rep.Records) != 1 || rep.Records[0].ExecutionState != "partial" {
		t.Fatal("record state lost")
	}
}

func TestMongoOutcomeUnknownAndNotStarted(t *testing.T) {
	for state, want := range map[mongodb.ExecutionState]string{mongodb.StateUncertain: "unknown", mongodb.StateNotExecuted: "not_started"} {
		rep := mongoExecutionReply("{}", "app", mongodb.Outcome{State: state}, errors.New("failed"))
		if rep.ExecutionState != want || rep.Ok {
			t.Fatalf("%+v", rep)
		}
	}
}

func TestMongoOutcomeUsesStructuredCandidate(t *testing.T) {
	rep := mongoExecutionReply("{}", "app", mongodb.Outcome{State: mongodb.StateSucceeded, Affected: 1, AffectedKnown: true, Rollback: []string{`{"delete":"c"}`}}, nil)
	if !rep.Ok || rep.RecoveryPlan == "" || len(rep.Rollback) != 0 {
		t.Fatalf("%+v", rep)
	}
}
