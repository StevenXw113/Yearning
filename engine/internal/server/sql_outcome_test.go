package server

import (
	"context"
	"engine/api"
	"testing"
)

func TestRegisteredSQLExecutionOutcome(t *testing.T) {
	for _, kind := range []string{"postgres", "doris", "mysql"} {
		t.Run(kind, func(t *testing.T) {
			r := newEngineRegistry()
			r.register(engineHandler{kind: kind, check: func(context.Context, *api.CheckRequest) (*api.CheckReply, error) {
				return &api.CheckReply{Ok: true}, nil
			}, exec: func(*Engine, context.Context, *api.ExecRequest) (*api.ExecReply, error) {
				return &api.ExecReply{Ok: true, Records: []*api.Record{{Status: "已执行", AffectRows: 3}, {Status: "已执行", AffectRows: 4}}}, nil
			}})
			rep, err := (&Engine{registry: r}).Exec(context.Background(), &api.ExecRequest{Source: &api.DataSource{Kind: kind}, Order: &api.Order{Sql: "x"}})
			if err != nil {
				t.Fatal(err)
			}
			if kind == "mysql" {
				if rep.ExecutionState != "" {
					t.Fatal("MySQL contract changed")
				}
				return
			}
			if rep.ExecutionState != "succeeded" || rep.Affected != 7 || !rep.AffectedKnown || rep.AffectUnit != "row" || rep.Records[1].ExecutionState != "succeeded" {
				t.Fatalf("missing SQL outcome: %+v", rep)
			}
		})
	}
}
