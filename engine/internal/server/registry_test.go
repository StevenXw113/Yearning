package server

import (
	"context"
	"strings"
	"testing"

	"engine/api"
)

func TestRegistryDispatch(t *testing.T) {
	r := newEngineRegistry()
	called := 0
	r.register(engineHandler{kind: "fixture", check: func(context.Context, *api.CheckRequest) (*api.CheckReply, error) {
		called++
		return &api.CheckReply{Ok: true}, nil
	}, exec: func(*Engine, context.Context, *api.ExecRequest) (*api.ExecReply, error) {
		called++
		return &api.ExecReply{Ok: true}, nil
	}})
	e := &Engine{registry: r}
	rep, err := e.Check(context.Background(), &api.CheckRequest{Sql: "x", RuleSet: &api.AuditRole{}, Source: &api.DataSource{Kind: "fixture"}})
	if err != nil || !rep.Ok {
		t.Fatalf("check: %+v %v", rep, err)
	}
	ex, err := e.Exec(context.Background(), &api.ExecRequest{Order: &api.Order{Sql: "x"}, RuleSet: &api.AuditRole{}, Source: &api.DataSource{Kind: "fixture"}})
	if err != nil || !ex.Ok || called != 2 {
		t.Fatalf("exec: %+v %v %d", ex, err, called)
	}
	q, _ := e.Query(context.Background(), &api.QueryRequest{Kind: "fixture", Sql: "x"})
	if q.Ok {
		t.Fatal("missing query capability accepted")
	}
	unknown, _ := e.Check(context.Background(), &api.CheckRequest{Sql: "x", Source: &api.DataSource{Kind: "absent"}})
	if unknown.Ok {
		t.Fatal("unknown engine accepted")
	}
	defer func() {
		if recover() == nil {
			t.Error("duplicate registration accepted")
		}
	}()
	r.register(engineHandler{kind: "fixture"})
}

func TestEmptyKindRejected(t *testing.T) {
	if normalizeKind("") != "" {
		t.Fatal("空 kind 不应被隐式映射为 mysql")
	}
	if normalizeKind(" MySQL ") != "mysql" {
		t.Fatal("显式 kind 仍应归一化")
	}
	e := NewEngine()
	for _, call := range []struct {
		name string
		run  func() (*api.CheckReply, *api.ExecReply, *api.QueryReply)
	}{
		{"check", func() (*api.CheckReply, *api.ExecReply, *api.QueryReply) {
			rep, _ := e.Check(context.Background(), &api.CheckRequest{Sql: "SELECT 1", RuleSet: &api.AuditRole{}, Source: &api.DataSource{}})
			return rep, nil, nil
		}},
		{"exec", func() (*api.CheckReply, *api.ExecReply, *api.QueryReply) {
			rep, _ := e.Exec(context.Background(), &api.ExecRequest{Order: &api.Order{Sql: "SELECT 1"}, RuleSet: &api.AuditRole{}, Source: &api.DataSource{}})
			return nil, rep, nil
		}},
		{"query", func() (*api.CheckReply, *api.ExecReply, *api.QueryReply) {
			rep, _ := e.Query(context.Background(), &api.QueryRequest{Sql: "SELECT 1"})
			return nil, nil, rep
		}},
	} {
		check, exec, query := call.run()
		rep := check
		if rep == nil {
			rep = (*api.CheckReply)(nil)
		}
		var ok bool
		var errText string
		switch {
		case check != nil:
			ok, errText = check.Ok, check.Error
		case exec != nil:
			ok, errText = exec.Ok, exec.Error
		case query != nil:
			ok, errText = query.Ok, query.Error
		}
		if ok || !strings.Contains(errText, "不支持") {
			t.Errorf("%s: 空 kind 应被明确拒绝, got ok=%v err=%q", call.name, ok, errText)
		}
	}
}

func TestBuiltinEnginesExplicitlyRegistered(t *testing.T) {
	for _, kind := range []string{"mysql", "postgres", "mongodb", "redis", "doris"} {
		if _, ok := builtinEngines.handlers[kind]; !ok {
			t.Errorf("engine %q 未显式注册", kind)
		}
	}
	if _, ok := builtinEngines.handlers[""]; ok {
		t.Error("空 kind 不应占用注册表条目")
	}
}
