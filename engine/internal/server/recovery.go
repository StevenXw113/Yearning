package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"engine/api"
	"time"
)

// bindRecoveryPlan identifies manual candidates; it does not authorize or execute them.
func bindRecoveryPlan(req *api.ExecRequest, rep *api.ExecReply, kind string, now time.Time) {
	if rep == nil || rep.RecoveryPlan == "" {
		return
	}
	discard := func() {
		rep.RecoveryPlan = ""
		attachRollbackWarning(rep.Records, "恢复候选缺少有效数据源身份或配置，已停止提供；请人工核对")
	}
	if req == nil || req.Source == nil || req.Order == nil {
		discard()
		return
	}
	id := req.Source.SourceID
	if id == "" {
		id = req.Order.SourceId
	}
	if id == "" || req.Source.Connection.Validate(kind) != nil || (req.Source.SourceID != "" && req.Order.SourceId != "" && req.Source.SourceID != req.Order.SourceId) {
		discard()
		return
	}
	var plan map[string]any
	if json.Unmarshal([]byte(rep.RecoveryPlan), &plan) != nil || plan == nil {
		discard()
		return
	}
	identity, _ := json.Marshal(struct {
		ID         string
		Kind       string
		Connection *api.ConnectionConfig
		Username   string
	}{id, kind, req.Source.Connection, req.Source.Username})
	sum := sha256.Sum256(identity)
	plan["source_id"] = id
	plan["source_fingerprint"] = hex.EncodeToString(sum[:])
	plan["database"] = req.Order.DataBase
	plan["work_id"] = req.Order.WorkId
	plan["created_at"] = now.UTC().Format(time.RFC3339Nano)
	plan["expires_at"] = now.Add(24 * time.Hour).UTC().Format(time.RFC3339Nano)
	plan["requires_manual_approval"] = true
	encoded, err := json.Marshal(plan)
	if err != nil {
		discard()
		return
	}
	rep.RecoveryPlan = string(encoded)
}
