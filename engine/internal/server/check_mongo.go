package server

import (
	"context"
	"encoding/json"
	"strings"

	"engine/api"
	mongoe "engine/mongo"
	"engine/mongoconn"
)

func checkMongoContext(ctx context.Context, req *api.CheckRequest) *api.CheckReply {
	policy, err := mongoPolicy(req.Source, req.RuleSet)
	if err != nil {
		return &api.CheckReply{Error: err.Error()}
	}
	engine := mongoe.New(nil)
	input := mongoe.Input{
		Command:  req.Sql,
		Database: req.Schema,
		Mode:     mongoe.Mode(req.GetMode()),
	}
	decision, err := engine.Audit(ctx, input, policy)
	if err != nil {
		return &api.CheckReply{Ok: false, Error: err.Error()}
	}
	if decision.Error != nil {
		return &api.CheckReply{Ok: false, Error: decision.Error.Error()}
	}
	staticBlocked := false
	for _, finding := range decision.Findings {
		if finding.Status == "" && finding.Level == mongoe.LevelError {
			staticBlocked = true
		}
	}
	if !staticBlocked && req.Source != nil && req.Source.Connection != nil {
		client, connectErr := connectMongo(ctx, req.Source)
		if connectErr == nil {
			defer mongoconn.Close(context.Background(), client)
			decision, err = mongoe.New(client).Audit(ctx, input, policy)
			if err != nil {
				return &api.CheckReply{Error: err.Error()}
			}
			if decision.Error != nil {
				return &api.CheckReply{Error: decision.Error.Error()}
			}
		} else if decision.Evidence != nil {
			decision.Evidence.Runtime.Reason = "CONNECTION_FAILED"
		}
	}
	blocked := mongoe.Blocked(decision.Findings) != nil
	rec := findingsRecord(strings.TrimSpace(req.Sql), req.Schema,
		mongoe.Messages(decision.Findings), mongoe.Severity(decision.Findings), blocked)
	applyMongoFindingMeta(rec, decision)
	records := []*api.Record{rec}
	return &api.CheckReply{Ok: true, Records: records}
}

func applyMongoFindingMeta(rec *api.Record, decision mongoe.Decision) {
	if rec == nil {
		return
	}
	if decision.Evidence != nil {
		rec.Plan, _ = json.Marshal(decision.Evidence)
	}
	for _, finding := range decision.Findings {
		status := finding.Status
		if status == "" {
			status = "FAIL"
		}
		action := "ALLOW"
		if status == "FAIL" {
			status = "HIT"
		}
		if status == "HIT" || status == "UNKNOWN" {
			switch finding.Level {
			case mongoe.LevelError:
				action = "DENY"
			case mongoe.LevelWarn:
				action = "WARN"
			default:
				action = "OBSERVE"
			}
		}
		rec.Findings = append(rec.Findings, api.Finding{RuleID: finding.RuleID, Category: string(finding.Category), Version: "mongo.runtime.v1", Status: status, Action: action, Level: string(finding.Level), Message: finding.Message, Reason: finding.Reason, Evidence: finding.Evidence, Source: "mongodb_engine", EvidenceTime: func() string {
			if decision.Evidence != nil {
				return decision.Evidence.ObservedAt
			}
			return ""
		}()})
	}
	seen := map[string]struct{}{}
	rec.RuleIDs = make([]string, 0, len(decision.Findings))
	for _, finding := range decision.Findings {
		if finding.Status == "PASS" || finding.Status == "NOT_APPLICABLE" {
			continue
		}
		if finding.RuleID == "" {
			continue
		}
		if _, ok := seen[finding.RuleID]; ok {
			continue
		}
		seen[finding.RuleID] = struct{}{}
		rec.RuleIDs = append(rec.RuleIDs, finding.RuleID)
	}
	if len(rec.RuleIDs) > 0 {
		rec.RuleID = rec.RuleIDs[0]
	}
}
