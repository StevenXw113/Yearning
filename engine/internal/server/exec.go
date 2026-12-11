package server

import (
	"context"
	"engine/governance"
	"strings"
	"time"

	"engine/api"
	"engine/internal/server/emetrics"
)

// Exec validates the envelope and dispatches to the registered engine.
func (e *Engine) Exec(ctx context.Context, req *api.ExecRequest) (*api.ExecReply, error) {
	if req == nil || req.Order == nil {
		return &api.ExecReply{Ok: false, Error: "工单为空"}, nil
	}
	if strings.TrimSpace(req.Order.Sql) == "" {
		return &api.ExecReply{Ok: false, Error: "工单 SQL 为空"}, nil
	}

	h, err := e.handler(req.Source.GetKind())
	if err != nil {
		return &api.ExecReply{Ok: false, Error: err.Error()}, nil
	}
	ctx, release, admissionErr := governance.Default.Acquire(ctx, req.Source, req.Actor, governance.Change)
	if admissionErr != nil {
		return &api.ExecReply{Error: admissionErr.Error(), ExecutionState: "not_started", AffectedKnown: true, Records: []*api.Record{{Sql: req.Order.Sql, Error: admissionErr.Error(), Level: 1, ExecutionState: "not_started", AffectedKnown: true}}}, nil
	}
	defer release()
	started := time.Now()
	defer func() { governance.Default.ObserveExecution(governance.Change, time.Since(started)) }()
	governance.BeginChange(ctx)
	emetrics.ActiveExecs.Add(1)
	defer emetrics.ActiveExecs.Add(-1)
	var rep *api.ExecReply
	if ruleErr := api.ValidateRules(h.kind, req.RuleSet); ruleErr != nil {
		rep = &api.ExecReply{Error: ruleErr.Error(), ExecutionState: "not_started", AffectedKnown: true}
	} else {
		rep, err = e.execWithDBA(ctx, h, req)
	}
	if rep != nil && (h.kind == "mongodb" || h.kind == "redis") && len(rep.Records) == 0 && (rep.ExecutionState == "" || rep.ExecutionState == "not_started") {
		rep.ExecutionState = "not_started"
		rep.AffectedKnown = true
		descriptor, _ := api.EngineByKind(h.kind)
		rep.AffectUnit = descriptor.AffectUnit
		rep.Records = []*api.Record{{Sql: req.Order.Sql, Status: "执行失败", Error: rep.Error, Level: 1, ExecutionState: rep.ExecutionState, AffectedKnown: true, AffectUnit: rep.AffectUnit}}
	}
	// 三种 SQL 引擎（mysql / postgres / doris）统一填充结果语义：
	// 执行状态、受影响行数是否已知、计量单位与逐条记录的同名语义。
	if rep != nil && rep.ExecutionState == "" {
		descriptor, ok := api.EngineByKind(h.kind)
		if ok && descriptor.Language == "sql" {
			rep.ExecutionState = "unknown"
			rep.AffectUnit = descriptor.AffectUnit
			if rep.Ok && err == nil {
				rep.ExecutionState = "succeeded"
				rep.AffectedKnown = true
			}
			for _, record := range rep.Records {
				if record == nil {
					continue
				}
				record.ExecutionState = "unknown"
				record.AffectUnit = descriptor.AffectUnit
				if rep.Ok && err == nil {
					record.ExecutionState = "succeeded"
					record.Affected = uint64(record.AffectRows)
					record.AffectedKnown = true
					rep.Affected += record.Affected
				}
			}
		}
	}
	if h.kind == "mongodb" || h.kind == "redis" {
		bindRecoveryPlan(req, rep, h.kind, time.Now())
	}
	if err == nil && rep != nil && rep.ExecutionState != "" && rep.ExecutionState != "unknown" {
		confirmed := true
		for _, r := range rep.Records {
			if r == nil || r.ExecutionState == "unknown" || r.ExecutionState == "" {
				confirmed = false
			}
		}
		if confirmed {
			governance.ConfirmChange(ctx)
		}
	}
	return rep, err
}

// orderType 工单类型 → dml/ddl。SQL 引擎（MySQL / PostgreSQL）判断是否包事务时用。
func orderType(t int32) string {
	if t == 1 {
		return "dml"
	}
	return "ddl"
}

// affectRowOverLimit 判断真实影响行数是否超过规则集上限（0 = 不限制）。
// DML 工单用 MaxAffectRows，DDL 工单用 MaxDdlAffectRows，与开关文案语义一致；
// 三条 SQL 执行路径（mysql / postgresql / doris）共用，执行期逐条语句比对。
func affectRowOverLimit(rules *api.AuditRole, tp string, rows uint32) (bool, uint32) {
	var limit uint32
	if rules != nil {
		if tp == "dml" {
			limit = rules.GetMaxAffectRows()
		} else {
			limit = rules.GetMaxDdlAffectRows()
		}
	}
	return limit > 0 && rows > limit, limit
}

// attachRollbackWarning 把回滚抓取/生成的异常挂到最后一条执行记录上。
// 状态保持「已执行/执行失败」不变、只补说明——与 Mongo 执行器的 Warning
// 呈现方式一致（rec.Error 随执行明细落库展示）。静默吞掉会让 backup=1 的
// 工单在审批人不知情的情况下没有回滚语句。
func attachRollbackWarning(recs []*api.Record, warn string) {
	if warn == "" || len(recs) == 0 {
		return
	}
	last := recs[len(recs)-1]
	if last.Error == "" {
		last.Error = warn
		return
	}
	last.Error += "\n" + warn
}
