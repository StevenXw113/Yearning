package server

import (
	"context"
	"engine/api"
	"engine/dba"
	"engine/internal/sqltext"
	"fmt"
)

func hasDBAPolicy(kind string) bool {
	switch kind {
	case "mysql", "postgres", "doris", "redis", "mongodb", "hbase":
		return true
	}
	return false
}

// Mandatory approval replaces only the corresponding high-risk rule switches;
// all unrelated rules and their configured levels are retained.
func dbaAuditRules(kind string, role *api.AuditRole) *api.AuditRole {
	copy := api.AuditRole{}
	if role != nil {
		copy = *role
	}
	switch kind {
	case "mysql":
		copy.DdlEnableDropTable = true
		copy.DdlEnableDropDatabase = true
		copy.DdlForbidTruncate = false
	case "redis":
		copy.RedisForbidDangerous = false
		copy.RedisForbidAdmin = false
		copy.RedisForbidAclChange = false
		copy.RedisForbidModuleChange = false
		copy.RedisForbidReplica = false
		copy.RedisForbidClusterChange = false
		copy.RedisForbidScript = false
		copy.RedisForbidScriptManagement = false
		copy.RedisForbidMigration = false
		copy.RedisForbidRename = false
		copy.RedisCopyOverwrite = false
	}
	return &copy
}

func dbaRecord(sql, schema string, r dba.Requirement) *api.Record {
	return &api.Record{Sql: sql, Schema: schema, Status: "需 DBA 特批", Level: 1, Error: r.Message,
		RuleID: r.RuleID, RuleIDs: []string{r.RuleID}, RequiresDBAApproval: true}
}

// Baseline records are separate from ordinary errors, so the UI can permit
// submission for approval without hiding any blocking audit finding.
func appendDBARecords(reply *api.CheckReply, kind, sql, schema string) {
	if reply == nil || kind == "mongodb" {
		return
	}
	seen := map[string]bool{}
	for _, rec := range reply.Records {
		if rec == nil {
			continue
		}
		r, err := dba.Check(kind, rec.Sql)
		if err == nil && r.Required && !seen[rec.Sql] {
			seen[rec.Sql] = true
			reply.Records = append(reply.Records, dbaRecord(rec.Sql, schema, r))
		}
	}
	if len(seen) == 0 {
		r, err := dba.Check(kind, sql)
		if err == nil && r.Required {
			reply.Records = append(reply.Records, dbaRecord(sql, schema, r))
		}
	}
}

func (e *Engine) execWithDBA(ctx context.Context, h engineHandler, req *api.ExecRequest) (*api.ExecReply, error) {
	if h.kind == "hbase" && req.Source.Connection != nil && req.Source.Connection.HBase != nil && req.Source.Connection.HBase.Access == "" {
		return rejectedDBAExecution(api.HBaseReadOnly), nil
	}
	if !hasDBAPolicy(h.kind) {
		return h.exec(e, ctx, req)
	}
	r, err := dba.Check(h.kind, req.Order.Sql)
	if err != nil {
		return rejectedDBAExecution("高危操作识别失败: " + err.Error()), nil
	}
	if !r.Required {
		return h.exec(e, ctx, req)
	}
	if !dba.Valid(req.DBAApproval) {
		return rejectedDBAExecution(r.Message + "；特批未通过或审批人、理由不完整"), nil
	}
	copy := *req
	copy.RuleSet = dbaAuditRules(h.kind, req.RuleSet)
	var warnings []string
	if h.kind == "mysql" || h.kind == "postgres" || h.kind == "doris" {
		audit, err := h.check(ctx, &api.CheckRequest{Sql: req.Order.Sql, Schema: req.Order.DataBase, Source: req.Source, RuleSet: copy.RuleSet, Mode: "write"})
		if err != nil {
			return rejectedDBAExecution("执行前审核失败: " + err.Error()), nil
		}
		if audit == nil || !audit.Ok {
			message := "审核服务未返回结果"
			if audit != nil {
				message = audit.Error
			}
			return rejectedDBAExecution("执行前审核失败: " + message), nil
		}
		for _, record := range audit.Records {
			if record != nil && record.Level == 1 {
				return rejectedDBAExecution("DBA 特批不豁免普通阻断规则: " + record.Error), nil
			}
			if record != nil && record.Error != "" {
				warnings = append(warnings, record.Error)
			}
		}
	}
	reply, err := h.exec(e, ctx, &copy)
	if reply != nil {
		for _, warning := range warnings {
			attachRollbackWarning(reply.Records, warning)
		}
	}
	return reply, err
}

func rejectedDBAExecution(message string) *api.ExecReply {
	return &api.ExecReply{Error: message, ExecutionState: "not_started", AffectedKnown: true}
}

func validateNativeDBA(stmts []string, options sqltext.Options, approval *api.DBAApproval) error {
	for _, stmt := range stmts {
		tokens, err := sqltext.Scan(stmt, options)
		if err != nil {
			return err
		}
		if r := dba.SQLRequirement(tokens); r.Required && !dba.Valid(approval) {
			return fmt.Errorf("%s；特批未完成", r.Message)
		}
	}
	return nil
}
