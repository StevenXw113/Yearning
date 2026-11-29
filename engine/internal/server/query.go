package server

import (
	"context"
	"strings"

	"engine/api"
)

// Query 将用户的查询 SQL 拆分为若干独立语句并逐条做语法/合规预检。
// Yearning 侧随后对每条返回的 Record.SQL 在本地执行取数，因此本方法不真正连库，
// 仅负责拆分与校验；敏感字段词表原样带回供 Yearning 本地收敛展示。
//
// Registered query handlers only preflight SQL; data retrieval stays in the main service.
func (e *Engine) Query(_ context.Context, req *api.QueryRequest) (*api.QueryReply, error) {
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
	return h.query(req), nil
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
