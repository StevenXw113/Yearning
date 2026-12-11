package server

import (
	"context"
	"encoding/json"
	"strings"

	"engine/api"
	mongoe "engine/mongo"
	"engine/mongoconn"
	"engine/ruleset"
)

// isMongoSource 判断审核目标是否为 MongoDB 数据源（kind 由主程序按 db_type 映射）。
func isMongoSource(src *api.DataSource) bool {
	return src != nil && strings.EqualFold(src.GetKind(), "mongodb")
}

// checkMongo 审核 MongoDB 命令。规则集统一由 CheckRequest.RuleSet 承载，
// 经 MongoDefinitionFromAPI 转换后强制启用 DBA 硬底线规则。
func checkMongo(req *api.CheckRequest) *api.CheckReply {
	return checkMongoContext(context.Background(), req)
}

func checkMongoContext(ctx context.Context, req *api.CheckRequest) *api.CheckReply {
	def := ruleset.MongoDefinitionFromAPI(req.RuleSet)
	ruleset.EnforceMongoDBAApprovalRules(&def)
	engine := mongoe.New(nil)
	input := mongoe.Input{
		Command:  req.Sql,
		Database: req.Schema,
		Mode:     mongoe.Mode(req.GetMode()),
	}
	decision, err := engine.AuditDefinition(ctx, input, def)
	if err != nil {
		return &api.CheckReply{Ok: false, Error: err.Error()}
	}
	if decision.Error != nil {
		return &api.CheckReply{Ok: false, Error: decision.Error.Error()}
	}
	staticBlocked := false
	for _, finding := range decision.Findings {
		if finding.Status == "" && finding.Level == mongoe.LevelError && !finding.RequiresDBAApproval {
			staticBlocked = true
		}
	}
	if !staticBlocked && req.Source != nil && req.Source.Connection != nil {
		client, connectErr := connectMongo(ctx, req.Source)
		if connectErr == nil {
			defer mongoconn.Close(context.Background(), client)
			decision, err = mongoe.New(client).AuditDefinition(ctx, input, def)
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
	var baseline, ordinary []mongoe.Finding
	for _, finding := range decision.Findings {
		if finding.RequiresDBAApproval {
			baseline = append(baseline, finding)
		} else {
			ordinary = append(ordinary, finding)
		}
	}
	decision.Findings = ordinary
	decision.RequiresDBAApproval = false
	blocked := mongoe.Blocked(ordinary) != nil
	rec := findingsRecord(strings.TrimSpace(req.Sql), req.Schema,
		mongoe.Messages(ordinary), mongoe.Severity(ordinary), blocked)
	applyMongoFindingMeta(rec, decision)
	records := []*api.Record{rec}
	for _, finding := range baseline {
		records = append(records, &api.Record{Sql: req.Sql, Schema: req.Schema, Status: "需 DBA 特批", Level: 1, Error: finding.Message, RuleID: finding.RuleID, RuleIDs: []string{finding.RuleID}, RequiresDBAApproval: true})
	}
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
	rec.RequiresDBAApproval = decision.RequiresDBAApproval
}
