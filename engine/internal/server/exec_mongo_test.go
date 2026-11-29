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
		Order:  &api.Order{Sql: `{"delete":"orders","deletes":[{"q":{"tenant":1},"limit":0}]}`},
		Rules:  rules,
		Source: &api.DataSource{Kind: "mongodb"},
	}
	rep, err := new(Engine).execMongo(context.Background(), req)
	if err != nil || rep == nil || rep.Ok || !strings.Contains(rep.Error, "deletes[0].limit") {
		t.Fatalf("expected execution-time rule rejection, got %+v, %v", rep, err)
	}
	rules.MongoRules.RuleLevels = map[string]string{"MongoForbidMultiWrite": "warn"}
	warns, err := recheckMongoRules(req, ruleset.MongoDefinitionFromAPI(req.Rules))
	if err != nil || len(warns) != 1 || !strings.Contains(warns[0], "deletes[0].limit") {
		t.Fatalf("expected execution-time warning, got %v, %v", warns, err)
	}
}

func TestExecMongoDBAApprovalDoesNotMaskNormalError(t *testing.T) {
	def := ruleset.Definition{
		SchemaVersion: ruleset.SchemaVersion,
		Dialect:       ruleset.DialectMongoDB,
		Dialects:      []string{string(ruleset.DialectMongoDB)},
		Scope:         ruleset.ScopeDataSource,
		Rules: []ruleset.Rule{
			{ID: "mongo.collection.drop", Enabled: true, Level: ruleset.LevelError},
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
		DBAApproval: &api.DBAApproval{
			Approved: true,
			Approver: "dba",
			Reason:   "approved after impact review",
		},
	}
	_, err := recheckMongoRules(req, def)
	if err == nil || !strings.Contains(err.Error(), "legacy") || strings.Contains(err.Error(), "DBA 特批未完成") {
		t.Fatalf("expected normal prefix rejection, got %v", err)
	}

	req.DBAApproval = nil
	decision, err := mongoe.New(nil).AuditDefinitionWithApproval(nil, mongoe.Input{
		Command: req.Order.Sql,
		Mode:    mongoe.ModeWrite,
	}, def, req.DBAApproval)
	if err != nil || decision.Error != nil {
		t.Fatalf("audit failed: decision=%+v error=%v", decision, err)
	}
	if !decision.RequiresDBAApproval {
		t.Fatalf("expected DBA approval requirement, got %+v", decision)
	}
}
