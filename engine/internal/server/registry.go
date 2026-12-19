package server

import (
	"context"
	"engine/api"
	"engine/internal/hbase"
	"fmt"
	"strings"
)

type engineHandler struct {
	kind  string
	check func(context.Context, *api.CheckRequest) (*api.CheckReply, error)
	exec  func(*Engine, context.Context, *api.ExecRequest) (*api.ExecReply, error)
	query func(context.Context, *api.QueryRequest) *api.QueryReply
}

type engineRegistry struct{ handlers map[string]engineHandler }

func newEngineRegistry() *engineRegistry {
	return &engineRegistry{handlers: make(map[string]engineHandler)}
}

// normalizeKind 只做大小写与空白归一化。空 kind 不再隐式映射为 mysql：
// 数据源类型必须显式声明，否则按未支持类型拒绝，避免静默按 MySQL 审核。
func normalizeKind(kind string) string {
	return strings.ToLower(strings.TrimSpace(kind))
}
func (r *engineRegistry) register(h engineHandler) {
	h.kind = strings.ToLower(strings.TrimSpace(h.kind))
	if h.kind == "" {
		panic("engine: empty kind")
	}
	if _, ok := r.handlers[h.kind]; ok {
		panic("engine: duplicate kind " + h.kind)
	}
	if h.check == nil || h.exec == nil {
		panic("engine: missing check/exec handler for " + h.kind)
	}
	r.handlers[h.kind] = h
}
func (e *Engine) handler(kind string) (engineHandler, error) {
	r := e.registry
	if r == nil {
		r = builtinEngines
	}
	kind = normalizeKind(kind)
	if kind == "" {
		return engineHandler{}, fmt.Errorf("引擎暂不支持空数据源类型，请显式配置数据源类型（mysql / postgres / mongodb / redis / doris / hbase）")
	}
	h, ok := r.handlers[kind]
	if !ok {
		return engineHandler{}, fmt.Errorf("引擎暂不支持该数据源类型: %s，请检查数据源配置", kind)
	}
	return h, nil
}

var builtinEngines = func() *engineRegistry {
	r := newEngineRegistry()
	r.register(engineHandler{kind: "mysql", check: func(ctx context.Context, r *api.CheckRequest) (*api.CheckReply, error) { return checkSQL(ctx, r), nil }, exec: (*Engine).execSQL, query: querySQL})
	r.register(engineHandler{kind: "postgres", check: func(ctx context.Context, r *api.CheckRequest) (*api.CheckReply, error) {
		return checkPostgreSQL(ctx, r), nil
	}, exec: (*Engine).execPostgreSQL, query: queryPostgreSQL})
	r.register(engineHandler{kind: "mongodb", check: func(ctx context.Context, r *api.CheckRequest) (*api.CheckReply, error) {
		return checkMongoContext(ctx, r), nil
	}, exec: (*Engine).execMongo})
	r.register(engineHandler{kind: "redis", check: func(_ context.Context, r *api.CheckRequest) (*api.CheckReply, error) { return checkRedis(r), nil }, exec: (*Engine).execRedis})
	r.register(engineHandler{kind: "doris", check: func(ctx context.Context, r *api.CheckRequest) (*api.CheckReply, error) {
		return checkDoris(ctx, r), nil
	}, exec: (*Engine).execDoris, query: queryDoris})
	r.register(engineHandler{kind: "hbase", check: func(_ context.Context, r *api.CheckRequest) (*api.CheckReply, error) {
		if r.Mode != "query" {
			return &api.CheckReply{Error: api.HBaseReadOnly}, nil
		}
		if err := hbase.Preflight(r.Source, r.Schema, r.Sql); err != nil {
			return &api.CheckReply{Error: err.Error()}, nil
		}
		return &api.CheckReply{Ok: true, Records: []*api.Record{{Sql: r.Sql}}}, nil
	}, exec: func(_ *Engine, _ context.Context, _ *api.ExecRequest) (*api.ExecReply, error) {
		return &api.ExecReply{Error: api.HBaseReadOnly, ExecutionState: "not_started", AffectedKnown: true, AffectUnit: "row"}, nil
	}})
	return r
}()
