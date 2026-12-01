package server

import (
	"strings"

	"engine/api"
	mongoe "engine/mongo"
	"engine/ruleset"
)

// isMongoSource 判断审核目标是否为 MongoDB 数据源（kind 由主程序按 db_type 映射）。
func isMongoSource(src *api.DataSource) bool {
	return src != nil && strings.EqualFold(src.GetKind(), "mongodb")
}

// checkMongo 审核 MongoDB 命令。规则集统一由 CheckRequest.RuleSet 承载，
// 经 MongoDefinitionFromAPI 转换后强制启用 DBA 硬底线规则。
func checkMongo(req *api.CheckRequest) *api.CheckReply {
	def := ruleset.MongoDefinitionFromAPI(req.RuleSet)
	ruleset.EnforceMongoDBAApprovalRules(&def)
	engine := mongoe.New(nil)
	decision, err := engine.AuditDefinition(nil, mongoe.Input{
		Command:  req.Sql,
		Database: req.Schema,
		Mode:     mongoe.Mode(req.GetMode()),
	}, def)
	if err != nil {
		return &api.CheckReply{Ok: false, Error: err.Error()}
	}
	if decision.Error != nil {
		return &api.CheckReply{Ok: false, Error: decision.Error.Error()}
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
	seen := map[string]struct{}{}
	rec.RuleIDs = make([]string, 0, len(decision.Findings))
	for _, finding := range decision.Findings {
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
