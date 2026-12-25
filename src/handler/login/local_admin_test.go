package login

import (
	"testing"
	"time"
)

func TestLocalAdminAttemptLimit(t *testing.T) {
	var w attemptWindow
	now := time.Now()
	for i := 0; i < 5; i++ {
		if !w.allow(now) {
			t.Fatal("unexpected throttle")
		}
	}
	if w.allow(now.Add(59*time.Second)) || !w.allow(now.Add(time.Minute)) {
		t.Fatal("incorrect throttle window")
	}
}
