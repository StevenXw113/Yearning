package server

import (
	"encoding/json"
	"engine/api"
	"strings"
	"testing"
	"time"
)

func TestRecoveryBindingContainsIdentityAndExpiry(t *testing.T) {
	rep := &api.ExecReply{RecoveryPlan: `{"kind":"redis","mode":"manual_review"}`}
	req := &api.ExecRequest{Source: &api.DataSource{SourceID: "s1", Kind: "redis", Password: "SENTINEL", Connection: &api.ConnectionConfig{Kind: "redis", Redis: &api.RedisConnectionConfig{Address: "localhost", Mode: "standalone"}}}, Order: &api.Order{SourceId: "s1", DataBase: "db0", WorkId: "w1"}}
	bindRecoveryPlan(req, rep, "redis", time.Unix(100, 0))
	var p map[string]any
	if err := json.Unmarshal([]byte(rep.RecoveryPlan), &p); err != nil {
		t.Fatal(err)
	}
	if p["source_id"] != "s1" || p["database"] != "db0" || p["work_id"] != "w1" || p["source_fingerprint"] == "" || p["expires_at"] == "" || strings.Contains(rep.RecoveryPlan, "SENTINEL") {
		t.Fatalf("invalid bound plan %s", rep.RecoveryPlan)
	}
	// 恢复候选不再带版本字段
	if _, ok := p["version"]; ok {
		t.Fatalf("恢复候选不应带 version: %s", rep.RecoveryPlan)
	}
}
func TestRecoveryBindingRequiresSourceIdentity(t *testing.T) {
	rep := &api.ExecReply{RecoveryPlan: "{}"}
	bindRecoveryPlan(&api.ExecRequest{Source: &api.DataSource{}, Order: &api.Order{}}, rep, "mongodb", time.Now())
	if rep.RecoveryPlan != "" {
		t.Fatal("unbound recovery candidate exposed")
	}
}
