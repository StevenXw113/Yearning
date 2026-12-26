package server

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"engine/api"
	mongoe "engine/mongo"
	"engine/ruleset"
)

func TestConnectMongoRejectsInvalidConfig(t *testing.T) {
	for _, ds := range []*api.DataSource{nil, {}, {Ip: "localhost", Password: "secret"}} {
		if client, err := connectMongo(context.Background(), ds); err == nil {
			if client != nil {
				t.Fatal("invalid configuration created client")
			}
			t.Fatal("invalid configuration accepted")
		}
	}
}

// An enabled change rule must stop the order before connecting to MongoDB.
func TestExecMongoRechecksMultiWrite(t *testing.T) {
	rules := &api.AuditRole{MongoRules: api.MongoRules{MongoForbidMultiWrite: true}}
	req := &api.ExecRequest{
		Order:   &api.Order{Sql: `{"delete":"orders","deletes":[{"q":{"tenant":1},"limit":0}]}`},
		RuleSet: rules,
		Source:  &api.DataSource{Kind: "mongodb"},
	}
	rep, err := new(Engine).execMongo(context.Background(), req)
	if err != nil || rep == nil || rep.Ok || !strings.Contains(rep.Error, "deletes[0].limit") {
		t.Fatalf("expected execution-time rule rejection, got %+v, %v", rep, err)
	}
	rules.MongoRules.RuleLevels = map[string]string{"MongoForbidMultiWrite": "warn"}
	warns, err := recheckMongoRules(req, req.RuleSet)
	if err != nil || len(warns) != 1 || !strings.Contains(warns[0], "deletes[0].limit") {
		t.Fatalf("expected execution-time warning, got %v, %v", warns, err)
	}
}

func TestExecMongoDropWarningDoesNotMaskPrefixError(t *testing.T) {
	def := ruleset.Definition{
		Dialect: ruleset.DialectMongoDB,
		Scope:   ruleset.ScopeDataSource,
		Rules: []ruleset.Rule{
			{ID: "mongo.collection.drop", Enabled: true, Level: ruleset.LevelWarn},
			{
				ID:      "mongo.collection_prefix",
				Enabled: true,
				Level:   ruleset.LevelError,
				Params:  json.RawMessage(`{"prefix":"app_"}`),
			},
		},
	}
	req := &api.ExecRequest{
		Order: &api.Order{Sql: `{"drop":"legacy"}`},
	}
	policy, err := ruleset.Compile(def)
	if err != nil {
		t.Fatal(err)
	}
	_, err = recheckMongoRules(req, policy)
	if err == nil || !strings.Contains(err.Error(), "legacy") {
		t.Fatalf("expected normal prefix rejection, got %v", err)
	}

	decision, err := mongoe.New(nil).Audit(nil, mongoe.Input{
		Command: req.Order.Sql,
		Mode:    mongoe.ModeWrite,
	}, policy)
	if err != nil || decision.Error != nil {
		t.Fatalf("audit failed: decision=%+v error=%v", decision, err)
	}
	if decision.Allowed || len(decision.Findings) < 2 {
		t.Fatalf("expected both findings, got %+v", decision)
	}
}

func TestMongoAdvisoryDoesNotMutatePolicy(t *testing.T) {
	role := &api.AuditRole{MongoRules: api.MongoRules{MongoForbidMultiWrite: true, RuleLevels: map[string]string{"MongoForbidMultiWrite": "error"}}}
	test, err := mongoPolicy(&api.DataSource{TestAdvisory: true, SourceID: "test"}, role)
	if err != nil || test.MongoRules.RuleLevels["MongoForbidMultiWrite"] != "warn" || role.MongoRules.RuleLevels["MongoForbidMultiWrite"] != "error" {
		t.Fatal("advisory leaked into original policy", err)
	}
	if _, err := mongoPolicy(nil, nil); err == nil {
		t.Fatal("accepted nil rule set")
	}
}
