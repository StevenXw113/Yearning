package server

import (
	"context"
	"engine/api"
	"strings"
	"testing"
)

func TestMongoExecuteRechecksRulesBeforeConnection(t *testing.T) {
	rules := &api.AuditRole{MongoRules: api.MongoRules{Version: 1}}
	rules.MongoForbidDropCollection = true
	rep, err := NewEngine().Exec(context.Background(), &api.ExecRequest{
		Source: &api.DataSource{Kind: "mongodb"}, Order: &api.Order{Sql: "{\"drop\":\"users\"}", DataBase: "app"}, Rules: rules,
	})
	if err != nil || rep.Ok || strings.Contains(rep.Error, "连接") || !strings.Contains(rep.Error, "drop") {
		t.Fatalf("must block by rule before connecting: %+v %v", rep, err)
	}
}
