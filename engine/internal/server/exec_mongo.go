package server

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"engine/api"
	mongoe "engine/mongo"
	"engine/mongoconn"
	"engine/mongodb"
	"engine/ruleset"

	"go.mongodb.org/mongo-driver/v2/mongo"
)

// connectMongo uses the same URI, authentication and TLS options as metadata queries.
func connectMongo(ctx context.Context, ds *api.DataSource) (*mongo.Client, error) {
	if ds == nil {
		return nil, fmt.Errorf("数据源为空")
	}
	if err := ds.Connection.Validate("mongodb"); err != nil {
		return nil, err
	}
	c := ds.Connection.MongoDB
	return mongoconn.Open(ctx, mongoconn.Config{Address: c.Address, Port: c.Port, Username: ds.Username, Password: ds.Password, AuthDB: c.AuthDB, CA: ds.Ca, Cert: ds.Cert, Key: ds.Key})
}

// mongoExecDefinition 从请求的规则集构造生效的 MongoDB 规则集；DBA 硬底线规则
// 始终强制启用，与提交的规则集内容无关。
func mongoExecDefinition(req *api.ExecRequest) (ruleset.Definition, error) {
	if req == nil || req.Order == nil {
		return ruleset.Definition{}, fmt.Errorf("MongoDB 工单为空")
	}
	def := mongoPolicy(req.Source, req.RuleSet)
	return def, ruleset.ValidateMongoDefinition(def)
}

// execMongo validates current policy and maps confirmed or uncertain execution outcomes.
// DBA approval, rule-set validation and the pre-execution recheck all happen before
// connectMongo; snapshot compensation is a candidate requiring independent review.
func (e *Engine) execMongo(ctx context.Context, req *api.ExecRequest) (*api.ExecReply, error) {
	def, err := mongoExecDefinition(req)
	if err != nil {
		return &api.ExecReply{Ok: false, Error: err.Error()}, nil
	}
	// 审批到执行之间规则集可能收紧：用当前规则集再审一次，error 级中止、
	// warn 级随执行明细留痕；特批只豁免 DBA 硬底线，不豁免普通 error 级规则。
	warns, recheckErr := recheckMongoRules(req, def)
	if recheckErr != nil {
		return &api.ExecReply{Ok: false, Error: recheckErr.Error()}, nil
	}
	cmd, err := mongodb.ParseCommand(req.Order.Sql)
	if err != nil {
		return &api.ExecReply{Ok: false, Error: "工单内容不是合法的 MongoDB 命令 JSON：" + err.Error()}, nil
	}
	if _, err := mongodb.Validate(cmd); err != nil {
		return &api.ExecReply{Ok: false, Error: err.Error()}, nil
	}

	client, err := connectMongo(ctx, req.Source)
	if err != nil {
		return &api.ExecReply{Ok: false, Error: "连接 MongoDB 失败: " + err.Error()}, nil
	}
	defer func() { _ = mongoconn.Close(context.Background(), client) }()
	decision, auditErr := mongoe.New(client).AuditDefinitionWithApproval(ctx, mongoe.Input{Command: req.Order.Sql, Database: req.Order.DataBase, Mode: mongoe.ModeWrite}, def, req.DBAApproval)
	if auditErr != nil || decision.Error != nil || !decision.Allowed {
		message := mongoe.Messages(decision.Findings)
		if auditErr != nil {
			message = auditErr.Error()
		}
		if decision.Error != nil {
			message = decision.Error.Error()
		}
		rec := &api.Record{Sql: req.Order.Sql, Schema: req.Order.DataBase, Status: "执行前复核未通过", Level: 1, Error: message, ExecutionState: "not_started", AffectedKnown: true, AffectUnit: "document"}
		applyMongoFindingMeta(rec, decision)
		return &api.ExecReply{Error: message, ExecutionState: "not_started", AffectedKnown: true, AffectUnit: "document", Records: []*api.Record{rec}}, nil
	}
	warns = nil
	for _, finding := range decision.Findings {
		if finding.Status != "PASS" && finding.Status != "NOT_APPLICABLE" && finding.Message != "" {
			warns = append(warns, finding.Message)
		}
	}

	maxAffectRows := def.Settings.MaxAffectRows
	if maxAffectRows == 0 && req.RuleSet != nil {
		maxAffectRows = int(req.RuleSet.MongoMaxAffectRows)
	}
	if advisory(req.Source) {
		maxAffectRows = int(req.MaxAffectRows)
	} // MongoDB still enforces the snapshot count/bytes limits.
	// 注意（回归点）：createIndexes 的实时构建进度此前由主程序写 osc_info，
	// 引擎没有主程序的元数据库，这里不再挂 WatchIndexBuild 进度回传；
	// 索引构建完成与否仍由执行结果体现。见 design.md 语义核对第 4 条。
	out, err := mongodb.Execute(ctx, client, req.Order.DataBase, cmd, maxAffectRows)
	if advisory(req.Source) && def.Settings.MaxAffectRows > 0 && out.AffectedKnown && int64(out.Affected) > int64(def.Settings.MaxAffectRows) {
		warns = append(warns, "规则提醒：影响文档数量超过规则集上限")
	}
	rep := mongoExecutionReply(req.Order.Sql, req.Order.DataBase, out, err)
	if len(rep.Records) > 0 {
		applyMongoFindingMeta(rep.Records[0], decision)
		rep.Records[0].Schema = req.Order.DataBase
		notes := append(append([]string(nil), warns...), rep.Records[0].Error)
		rep.Records[0].Error = strings.Join(nonEmpty(notes), "；")
	}
	return rep, nil
}

// mongoExecutionReply retains outcome even when a write returns an error.
func mongoExecutionReply(command, database string, out mongodb.Outcome, err error) *api.ExecReply {
	state := string(out.State)
	switch out.State {
	case mongodb.StateNotExecuted:
		state = "not_started"
	case mongodb.StateUncertain:
		state = "unknown"
	}
	rep := &api.ExecReply{Ok: err == nil && state == "succeeded", ExecutionState: state, AffectedKnown: out.AffectedKnown, AffectUnit: "document"}
	if out.Affected >= 0 {
		rep.Affected = uint64(out.Affected)
	} else {
		rep.AffectedKnown = false
	}
	status := "执行失败"
	if rep.Ok {
		status = "已执行"
	} else if state == "partial" {
		status = "部分执行"
	} else if state == "unknown" {
		status = "结果未知"
	}
	rec := &api.Record{Sql: command, Status: status, ExecutionState: state, Affected: rep.Affected, AffectedKnown: rep.AffectedKnown, AffectUnit: rep.AffectUnit, Error: out.Warning}
	if err != nil {
		rep.Error = err.Error()
		rec.Error = err.Error()
		rec.Level = 1
	}
	if rep.Ok && len(out.Rollback) > 0 {
		// Snapshot compensation has no isolation guarantee and requires independent review.
		plan := struct {
			Kind     string   `json:"kind"`
			Database string   `json:"database"`
			Mode     string   `json:"mode"`
			Commands []string `json:"commands"`
			Warning  string   `json:"warning"`
		}{"mongodb", database, "manual_review", out.Rollback, "快照与写入非事务；执行前必须核对当前数据并重新审批"}
		encoded, _ := json.Marshal(plan)
		rep.RecoveryPlan = string(encoded)
	}
	rep.Records = []*api.Record{rec}
	return rep
}

// recheckMongoRules 执行前按当前规则集复检。有效 DBA 特批只放行硬底线，
// 不豁免普通 error 级规则；warning 级说明随执行明细返回。
func recheckMongoRules(req *api.ExecRequest, def ruleset.Definition) ([]string, error) {
	ruleset.EnforceMongoDBAApprovalRules(&def)
	engine := mongoe.New(nil)
	decision, err := engine.AuditDefinitionWithApproval(nil, mongoe.Input{
		Command:  req.Order.Sql,
		Database: req.Order.DataBase,
		Mode:     mongoe.ModeWrite,
	}, def, req.DBAApproval)
	if err != nil {
		return nil, fmt.Errorf("执行前复核失败: %w", err)
	}
	if decision.Error != nil {
		return nil, fmt.Errorf("执行前复核失败: %w", decision.Error)
	}
	// Static preflight precedes connection. Runtime findings are evaluated again
	// with the live client immediately before execution.
	static := decision.Findings[:0]
	for _, finding := range decision.Findings {
		if finding.Status == "" {
			static = append(static, finding)
		}
	}
	decision.Findings = static
	blocked := mongoe.Blocked(decision.Findings)
	if blocked != nil {
		if blocked.RequiresDBAApproval {
			return nil, fmt.Errorf("执行前复核发现 DBA 特批未完成: %s", decision.DBAApprovalMessage)
		}
		return nil, fmt.Errorf("执行前复核发现阻断级问题: %s", mongoe.Messages(decision.Findings))
	}
	var warns []string
	for _, finding := range decision.Findings {
		if finding.Message != "" {
			warns = append(warns, finding.Message)
		}
	}
	return warns, nil
}

func nonEmpty(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		if strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}
	return out
}
