package audit

import (
	"engine/api"
	"testing"
)

func TestCheckAlterRecords(t *testing.T) {
	if ok, reason := checkAlterRecords([]*api.Record{{Level: 2}, {Level: 1, Error: "blocked"}}); ok || reason == "" {
		t.Fatal("error did not block OSC")
	}
	if ok, reason := checkAlterRecords([]*api.Record{{Level: 0}, {Level: 2}, {Level: 3}}); !ok {
		t.Fatal(reason)
	}
}
