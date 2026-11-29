package personal

import (
	"Yearning-go/src/engine"
	"Yearning-go/src/model"
	"context"
	"engine/api"
	"errors"
	"testing"
)

func TestQueryPolicyFailsClosed(t *testing.T) {
	source := &model.CoreDataSource{DBType: model.DBTypeMongoDB}
	for _, stage := range []string{"rule", "transport", "nil", "rejected", "blocked"} {
		t.Run(stage, func(t *testing.T) {
			called := false
			load := func(int) (*engine.AuditRole, error) {
				if stage == "rule" {
					return nil, errors.New("offline")
				}
				return &engine.AuditRole{}, nil
			}
			check := func(context.Context, *api.CheckRequest) (*api.CheckReply, error) {
				called = true
				switch stage {
				case "transport":
					return nil, errors.New("offline")
				case "nil":
					return nil, nil
				case "rejected":
					return &api.CheckReply{Ok: false}, nil
				default:
					return &api.CheckReply{Ok: true, Records: []*api.Record{{Level: 1, Error: "blocked"}}}, nil
				}
			}
			if _, err := checkQueryPolicy(context.Background(), source, "db0", "GET x", load, check); err == nil {
				t.Fatal("unverified query allowed")
			}
			if stage == "rule" && called {
				t.Fatal("checker called after rule failure")
			}
		})
	}
}

func TestQueryPolicyKeepsWarning(t *testing.T) {
	load := func(int) (*engine.AuditRole, error) { return &engine.AuditRole{}, nil }
	check := func(_ context.Context, r *api.CheckRequest) (*api.CheckReply, error) {
		if r.Mode != "query" || r.Schema != "db1" || r.Source.Kind != "redis" {
			t.Fatalf("bad context: %+v", r)
		}
		return &api.CheckReply{Ok: true, Records: []*api.Record{{Level: 2, Error: "warning"}}}, nil
	}
	note, err := checkQueryPolicy(context.Background(), &model.CoreDataSource{DBType: model.DBTypeRedis}, "db1", "GET x", load, check)
	if err != nil || note != "warning" {
		t.Fatalf("%s %v", note, err)
	}
}
