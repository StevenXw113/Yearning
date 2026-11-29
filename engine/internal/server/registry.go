package server

import (
	"context"
	"engine/api"
	"fmt"
	"strings"
)

type engineHandler struct {
	kind  string
	check func(context.Context, *api.CheckRequest) (*api.CheckReply, error)
	exec  func(*Engine, context.Context, *api.ExecRequest) (*api.ExecReply, error)
	query func(*api.QueryRequest) *api.QueryReply
}

type engineRegistry struct{ handlers map[string]engineHandler }

func newEngineRegistry() *engineRegistry {
	return &engineRegistry{handlers: make(map[string]engineHandler)}
}
func normalizeKind(kind string) string {
	kind = strings.ToLower(strings.TrimSpace(kind))
	if kind == "" {
		return "mysql"
	}
	return kind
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
	r.register(engineHandler{kind: "mongodb", check: func(_ context.Context, r *api.CheckRequest) (*api.CheckReply, error) { return checkMongo(r), nil }, exec: (*Engine).execMongo})
	r.register(engineHandler{kind: "redis", check: func(_ context.Context, r *api.CheckRequest) (*api.CheckReply, error) { return checkRedis(r), nil }, exec: (*Engine).execRedis})
	r.register(engineHandler{kind: "doris", check: func(ctx context.Context, r *api.CheckRequest) (*api.CheckReply, error) {
		return checkDoris(ctx, r), nil
	}, exec: (*Engine).execDoris, query: queryDoris})
	return r
}()
