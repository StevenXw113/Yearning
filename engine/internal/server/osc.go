package server

import (
	"context"
	"engine/api"
	"engine/dba"
	"engine/governance"
	"engine/internal/datasource"
	"engine/internal/osc"
	"engine/internal/sourceconn"
	"time"
)

func (e *Engine) OSC(ctx context.Context, req *api.OSCRequest) *api.OSCReply {
	fail := func(message string) *api.OSCReply { return &api.OSCReply{Error: message, State: "not_started"} }
	if req == nil || req.Version != api.DataSourceContractVersion {
		return fail("OSC 契约版本无效")
	}
	if req.Operation == "start" || req.Operation == "validate" {
		if _, _, err := osc.Plan(req); err != nil {
			return fail(err.Error())
		}
		execution := req.Execution
		if err := datasource.For(0).ValidateConnection(sourceconn.FromAPI(execution.Source)); err != nil {
			return fail(err.Error())
		}
		if err := api.ValidateRules("mysql", execution.RuleSet); err != nil {
			return fail(err.Error())
		}
		class := governance.Review
		if req.Operation == "start" {
			class = governance.Change
		}
		var release func()
		var err error
		ctx, release, err = governance.Default.Acquire(ctx, execution.Source, req.Actor, class)
		if err != nil {
			return fail(err.Error())
		}
		capacity := osc.NewCapacity(release)
		defer capacity.ReleaseUnlessTransferred()
		if req.Operation == "start" {
			// The manager assumes ownership only after the durable start succeeds.
			ctx = osc.WithCapacity(ctx, capacity)
		}
		if req.Operation == "start" {
			ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			requirement, err := dba.Check("mysql", execution.Order.Sql)
			if err != nil {
				return fail("OSC 高危操作识别失败")
			}
			rules := execution.RuleSet
			if requirement.Required {
				if !dba.Valid(execution.DBAApproval) {
					return fail("OSC 缺少 DBA 特批")
				}
				rules = dbaAuditRules("mysql", rules)
			}
			h, err := e.handler("mysql")
			if err != nil {
				return fail(err.Error())
			}
			check, err := h.check(ctx, &api.CheckRequest{Sql: execution.Order.Sql, Schema: execution.Order.DataBase, Source: execution.Source, RuleSet: rules, Mode: "write"})
			if err != nil || check == nil || !check.Ok || check.Error != "" || len(check.Records) == 0 {
				return fail("OSC 执行前审核失败")
			}
			for _, record := range check.Records {
				if record == nil {
					return fail("OSC 执行前审核记录无效")
				}
				if record.Level == 1 {
					return fail("OSC 执行前审核阻断：" + record.Error)
				}
			}
		}
	}
	e.oscOnce.Do(func() {
		if e.osc == nil {
			e.osc = osc.NewManager()
		}
	})
	if req.Operation == "start" {
		governance.BeginChange(ctx)
	}
	rep := e.osc.Handle(ctx, req)
	if req.Operation == "start" && rep != nil && rep.State == "not_started" {
		governance.ConfirmChange(ctx)
	}
	return rep
}
