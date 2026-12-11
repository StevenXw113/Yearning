package server

import (
	"context"
	"engine/governance"
	"strings"
	"time"

	"engine/api"
)

// Query performs native SQL validation and a read-only policy preflight.
func (e *Engine) Query(ctx context.Context, req *api.QueryRequest) (*api.QueryReply, error) {
	if req == nil || strings.TrimSpace(req.Sql) == "" {
		return &api.QueryReply{Ok: false, Error: "SQL 不能为空"}, nil
	}
	h, err := e.handler(req.GetKind())
	if err != nil {
		return &api.QueryReply{Ok: false, Error: err.Error()}, nil
	}
	if h.query == nil {
		return &api.QueryReply{Ok: false, Error: "该引擎不提供 SQL 查询预检，请使用其专属查询入口"}, nil
	}
	if req.Source == nil {
		return h.query(ctx, req), nil
	}
	ctx, release, err := governance.Default.Acquire(ctx, req.Source, req.Actor, governance.Read)
	if err != nil {
		return &api.QueryReply{Error: err.Error()}, nil
	}
	defer release()
	started := time.Now()
	defer func() { governance.Default.ObserveExecution(governance.Read, time.Since(started)) }()
	return h.query(ctx, req), nil
}

// splitList 将逗号分隔的词表拆成切片。
func splitList(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	var out []string
	for _, p := range strings.Split(s, ",") {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}
