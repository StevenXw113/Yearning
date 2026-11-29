package server

import (
	"context"
	"engine/api"
	"testing"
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
	rep, err := e.Check(context.Background(), &api.CheckRequest{Sql: "x", Source: &api.DataSource{Kind: "fixture"}})
	if err != nil || !rep.Ok {
		t.Fatalf("check: %+v %v", rep, err)
	}
	ex, err := e.Exec(context.Background(), &api.ExecRequest{Order: &api.Order{Sql: "x"}, Source: &api.DataSource{Kind: "fixture"}})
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

func TestMySQLKindCompatibility(t *testing.T) {
	if normalizeKind("") != "mysql" || normalizeKind(" MySQL ") != "mysql" {
		t.Fatal("MySQL legacy kind changed")
	}
}
