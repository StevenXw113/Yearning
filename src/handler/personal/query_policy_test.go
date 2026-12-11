package personal

import (
	"Yearning-go/src/engine"
	"Yearning-go/src/lib/enc"
	"Yearning-go/src/model"
	"context"
	"engine/api"
	"errors"
	"testing"
)

func TestObjectPlanAuditUsesRequestCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := checkQuerySide(ctx, &model.CoreDataSource{DBType: model.DBTypePostgreSQL}, "app", "SELECT 1"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled plan audit dispatched: %v", err)
	}
}

func TestQueryPolicyFailsClosed(t *testing.T) {
	source := &model.CoreDataSource{DBType: model.DBTypeMongoDB, Connection: &api.ConnectionConfig{Kind: "mongodb", MongoDB: &api.MongoConnectionConfig{Address: "localhost", Port: 27017, AuthDB: "admin"}}}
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
			if stage != "rule" && !called {
				t.Fatal("fixture did not reach checker")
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
	note, err := checkQueryPolicy(context.Background(), &model.CoreDataSource{DBType: model.DBTypeRedis, Connection: &api.ConnectionConfig{Kind: "redis", Redis: &api.RedisConnectionConfig{Mode: "standalone", Address: "localhost", Port: 6379}}}, "db1", "GET x", load, check)
	if err != nil || note != "warning" {
		t.Fatalf("%s %v", note, err)
	}
}

func TestQueryPolicyPassesPersistedSource(t *testing.T) {
	previous := model.C.General.SecretKey
	model.C.General.SecretKey = "pv003-query-policy"
	t.Cleanup(func() { model.C.General.SecretKey = previous })
	source := &model.CoreDataSource{DBType: model.DBTypePostgreSQL, SourceId: "source", Username: "query_role", Password: enc.Encrypt(model.C.General.SecretKey, "fixture"), CAFile: "fixture-ca", Connection: &api.ConnectionConfig{Kind: "postgres", Postgres: &api.PostgresConnectionConfig{Address: "localhost", Port: 5432, Database: "business", SSLMode: "verify-full"}}}
	_, err := checkQueryPolicy(t.Context(), source, "app", "SELECT 1",
		func(int) (*engine.AuditRole, error) { return &engine.AuditRole{}, nil },
		func(_ context.Context, req *api.CheckRequest) (*api.CheckReply, error) {
			if req.Source.Connection == nil || req.Source.Connection.Postgres.Database != "business" || req.Source.Password != "fixture" || req.Source.Username != "query_role" || req.Source.Ca != "fixture-ca" {
				t.Fatalf("plan audit lost persisted connection or identity")
			}
			return &api.CheckReply{Ok: true}, nil
		})
	if err != nil {
		t.Fatal(err)
	}
}
