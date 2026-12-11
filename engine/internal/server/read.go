package server

import (
	"context"
	"encoding/json"
	"engine/api"
	"engine/governance"
	"engine/internal/datasource"
	"engine/internal/sourceconn"
	"engine/rediscommand"
	"errors"
	"strings"
	"time"
)

// Read combines the engine's existing preflight with actual bounded retrieval.
// Legacy /query keeps its preflight semantics for older callers.
func (e *Engine) Read(ctx context.Context, req *api.ReadRequest) (*api.ReadReply, error) {
	rep := &api.ReadReply{}
	fail := func(err error) (*api.ReadReply, error) { rep.Error = err.Error(); rep.Results = nil; return rep, nil }
	if req == nil || req.Version != api.DataSourceContractVersion || req.Source == nil || req.RuleSet == nil || strings.TrimSpace(req.SQL) == "" || strings.TrimSpace(req.Actor) == "" {
		return fail(errors.New("查询缺少数据源、操作者、规则或契约版本"))
	}
	h, err := e.handler(req.Source.Kind)
	if err != nil {
		return fail(err)
	}
	d, ok := api.EngineByKind(h.kind)
	if !ok {
		return fail(errors.New("未注册的数据源类型"))
	}
	if err := api.ValidateRules(h.kind, req.RuleSet); err != nil {
		return fail(err)
	}
	adapter := datasource.For(d.DBType)
	src := sourceconn.FromAPI(req.Source)
	if err := adapter.ValidateConnection(src); err != nil {
		return fail(err)
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	ctx, release, err := governance.Default.Acquire(ctx, req.Source, req.Actor, governance.Read)
	if err != nil {
		return fail(err)
	}
	defer release()
	started := time.Now()
	defer func() { governance.Default.ObserveExecution(governance.Read, time.Since(started)) }()
	src.Context = ctx
	// Copy request state; concurrent callers never share mutable limits or commands.
	request := *req
	if request.Limit == 0 || request.Limit > 10000 {
		request.Limit = 1000
	}
	var records []*api.Record
	if h.query != nil {
		check := h.query(ctx, &api.QueryRequest{Sql: request.SQL, Schema: request.Schema, Kind: h.kind, Source: request.Source, RuleSet: request.RuleSet, Limit: request.Limit, InsulateWordList: src.InsulateWordList})
		if check == nil || !check.Ok || check.Error != "" {
			if check == nil {
				return fail(errors.New("查询预检未返回结果"))
			}
			return fail(errors.New(check.Error))
		}
		records = check.Records
	} else {
		check, err := h.check(ctx, &api.CheckRequest{Sql: request.SQL, Schema: request.Schema, Source: request.Source, RuleSet: request.RuleSet, Lang: request.Lang, Mode: "query"})
		if err != nil {
			return fail(err)
		}
		if check == nil || !check.Ok || check.Error != "" {
			if check == nil {
				return fail(errors.New("查询预检未返回结果"))
			}
			return fail(errors.New(check.Error))
		}
		records = check.Records
	}
	if len(records) == 0 {
		return fail(errors.New("查询预检未产生可执行记录"))
	}
	notes := []string{}
	for _, r := range records {
		if r == nil {
			return fail(errors.New("无效的查询预检记录"))
		}
		for _, finding := range r.Findings {
			if finding.Action == "REQUIRE_APPROVAL" {
				return fail(errors.New("查询需专项审批，请从受控任务入口提交"))
			}
		}
		if r.Error != "" && r.Level <= 1 {
			return fail(errors.New(r.Error))
		}
		if r.Error != "" {
			notes = append(notes, r.Error)
		}
	}
	rep.Audit = strings.Join(notes, "；")
	// Validate all statements first. Stop on the first runtime error and return no partial data.
	totalBytes := 0
	if len(records) > 100 {
		return fail(errors.New("单次查询语句数超过 100 条"))
	}
	for _, record := range records {
		request.SQL = record.Sql
		if strings.TrimSpace(request.SQL) == "" {
			request.SQL = req.SQL
		}
		result, err := adapter.Read(ctx, src, &request)
		if err != nil {
			return fail(err)
		}
		if result == nil {
			return fail(errors.New("数据源未返回查询结果"))
		}
		encoded, err := json.Marshal(result)
		if err != nil {
			return fail(errors.New("查询结果编码失败"))
		}
		totalBytes += len(encoded)
		if totalBytes > 20<<20 {
			return fail(errors.New("单次查询总结果超过 20 MiB 预算"))
		}
		rep.Results = append(rep.Results, result)
	}
	if h.kind == "redis" {
		cmd, err := rediscommand.Parse(req.SQL)
		if err == nil && (cmd.Name == "SCAN" || cmd.Name == "HSCAN" || cmd.Name == "SSCAN" || cmd.Name == "ZSCAN") {
			rep.ScanPage = true
			if len(rep.Results) > 0 && len(rep.Results[0].Data) > 0 {
				rep.Cursor, _ = rep.Results[0].Data[0]["cursor"].(string)
			}
			rep.HasMore = rep.Cursor != "" && rep.Cursor != "0"
		}
	}
	rep.Ok = true
	return rep, nil
}
