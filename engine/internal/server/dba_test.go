package server

import (
	"context"
	"engine/api"
	"strings"
	"testing"
)

func TestDBAGateBeforeEngineDispatch(t *testing.T) {
	for _, tc := range [][2]string{{"mysql", "DROP TABLE t"}, {"postgres", "TRUNCATE t"}, {"doris", "DROP DATABASE app"}, {"redis", "RENAME a b"}, {"mongodb", `{"drop":"t"}`}} {
		for _, approval := range []*api.DBAApproval{nil, {Approved: true}, {Approved: true, Approver: "dba", Reason: " "}, {Approver: "dba", Reason: "rejected"}} {
			r := newEngineRegistry()
			r.register(engineHandler{kind: tc[0], check: func(context.Context, *api.CheckRequest) (*api.CheckReply, error) {
				t.Fatal("connected before approval")
				return nil, nil
			}, exec: func(*Engine, context.Context, *api.ExecRequest) (*api.ExecReply, error) {
				t.Fatal("executed before approval")
				return nil, nil
			}})
			e := &Engine{registry: r}
			rep, err := e.Exec(context.Background(), &api.ExecRequest{Order: &api.Order{Sql: tc[1]}, Source: &api.DataSource{Kind: tc[0]}, RuleSet: &api.AuditRole{}, DBAApproval: approval})
			if err != nil || rep.Ok || !strings.Contains(rep.Error, "DBA") || rep.ExecutionState != "not_started" {
				t.Fatalf("%s: %+v %v", tc[0], rep, err)
			}
		}
	}
}

func TestApprovedSQLStillAuditsOrdinaryRules(t *testing.T) {
	for _, level := range []uint32{1, 2, 3} {
		r := newEngineRegistry()
		executions := 0
		r.register(engineHandler{kind: "mysql", check: func(_ context.Context, req *api.CheckRequest) (*api.CheckReply, error) {
			if !req.RuleSet.DdlEnableDropTable {
				t.Fatal("baseline deletion toggle not superseded by mandatory approval")
			}
			return &api.CheckReply{Ok: true, Records: []*api.Record{{Sql: "DROP TABLE t", Level: level, Error: "ordinary rule"}}}, nil
		}, exec: func(*Engine, context.Context, *api.ExecRequest) (*api.ExecReply, error) {
			executions++
			return &api.ExecReply{Ok: true}, nil
		}})
		req := &api.ExecRequest{Order: &api.Order{Sql: "DROP TABLE t"}, Source: &api.DataSource{Kind: "mysql"}, RuleSet: &api.AuditRole{}, DBAApproval: &api.DBAApproval{Approved: true, Approver: "dba", Reason: "reviewed"}}
		rep, err := (&Engine{registry: r}).Exec(context.Background(), req)
		if err != nil || rep.Ok != (level != 1) || executions != map[bool]int{true: 1, false: 0}[level != 1] {
			t.Fatalf("level=%d: %+v %v executed=%d", level, rep, err, executions)
		}
		if req.RuleSet.DdlEnableDropTable {
			t.Fatal("persisted rule configuration mutated")
		}
	}
}

func TestAuditSeparatesMandatoryApprovalFromOrdinaryErrors(t *testing.T) {
	r := newEngineRegistry()
	r.register(engineHandler{kind: "mysql", check: func(_ context.Context, req *api.CheckRequest) (*api.CheckReply, error) {
		return &api.CheckReply{Ok: true, Records: []*api.Record{{Sql: "DROP TABLE t", Level: 1, Error: "ordinary error"}}}, nil
	}, exec: func(*Engine, context.Context, *api.ExecRequest) (*api.ExecReply, error) { return nil, nil }})
	rep, err := (&Engine{registry: r}).Check(context.Background(), &api.CheckRequest{Sql: "DROP TABLE t", Source: &api.DataSource{Kind: "mysql"}, RuleSet: &api.AuditRole{}})
	if err != nil || len(rep.Records) != 2 || rep.Records[0].RequiresDBAApproval || !rep.Records[1].RequiresDBAApproval {
		t.Fatalf("ordinary errors must remain independent: %+v %v", rep, err)
	}
}

func TestRedisApprovalPreservesKeyPolicy(t *testing.T) {
	e := NewEngine()
	for _, level := range []string{"error", "warn"} {
		rep, err := e.Exec(context.Background(), &api.ExecRequest{Order: &api.Order{Sql: "RENAME outside:a outside:b", DataBase: "db0"}, Source: &api.DataSource{Kind: "redis"}, RuleSet: &api.AuditRole{RedisRules: api.RedisRules{RedisForbidRename: true, RedisKeyPrefix: "app:", RuleLevels: map[string]string{"RedisKeyPrefix": level}}}, DBAApproval: &api.DBAApproval{Approved: true, Approver: "dba", Reason: "reviewed"}})
		if err != nil || rep.Ok {
			t.Fatalf("unexpected execution: %+v %v", rep, err)
		}
		if level == "error" && !strings.Contains(rep.Error, "键名") {
			t.Fatalf("ordinary blocking error lost: %+v", rep)
		}
		if level == "warn" && !strings.Contains(rep.Error, "连接 Redis") {
			t.Fatalf("warning should reach connection boundary: %+v", rep)
		}
	}
}

func TestMongoDBABaselineDoesNotHideOrdinaryErrors(t *testing.T) {
	rep, err := NewEngine().Check(context.Background(), &api.CheckRequest{Sql: `{"renameCollection":"app.t","to":"app.u"}`, Schema: "app", Source: &api.DataSource{Kind: "mongodb"}, RuleSet: &api.AuditRole{MongoRules: api.MongoRules{MongoCollectionPrefix: "safe_"}}})
	if err != nil || !rep.Ok {
		t.Fatalf("audit failed: %+v %v", rep, err)
	}
	var baseline, ordinary bool
	for _, rec := range rep.Records {
		if rec.RequiresDBAApproval {
			baseline = true
		} else if rec.Error != "" {
			ordinary = true
		}
	}
	if !baseline || !ordinary {
		t.Fatalf("baseline and ordinary findings must be separate: %+v", rep.Records)
	}
}
