package server

import (
	"context"
	"engine/api"
	"engine/internal/rediscmd"
	"errors"
	"strings"
	"testing"
)

func TestRedisOutcomeRetainsPartialAndUnknown(t *testing.T) {
	for _, state := range []rediscmd.ExecutionState{rediscmd.StatePartial, rediscmd.StateUnknown} {
		rep := redisExecutionReply("DEL a b", rediscmd.Outcome{State: state, Affected: 1, AffectedKnown: true, RecoveryPlan: "candidate"}, errors.New("lost acknowledgement"))
		if rep.Ok || rep.ExecutionState != string(state) || rep.Affected != 1 || !rep.AffectedKnown || rep.AffectUnit != "key" || rep.RecoveryPlan != "candidate" || len(rep.Records) != 1 || rep.Records[0].Affected != 1 {
			t.Fatalf("lost outcome: %+v", rep)
		}
	}
}
func TestRedisExecutionRechecksPolicyBeforeConnect(t *testing.T) {
	rules := &api.AuditRole{RedisRules: api.RedisRules{Version: 1}}
	rules.RedisKeyPrefix = "app:"
	rep, err := NewEngine().Exec(context.Background(), &api.ExecRequest{Source: &api.DataSource{Kind: "redis"}, Order: &api.Order{Sql: "SET other:k v EX 60", DataBase: "db0"}, Rules: rules})
	if err != nil || rep.Ok || !strings.Contains(rep.Error, "app:") || rep.ExecutionState != "not_started" {
		t.Fatalf("expected policy refusal: %+v, %v", rep, err)
	}
}

func TestRedisProxyWriteRefusedBeforeConnection(t *testing.T) {
	rep, err := NewEngine().Exec(context.Background(), &api.ExecRequest{Source: &api.DataSource{Kind: "redis", Connection: &api.ConnectionConfig{Version: 1, Kind: "redis", Redis: &api.RedisConnectionConfig{Address: "unreachable.invalid", Mode: "proxy"}}}, Order: &api.Order{Sql: "SET app:k v EX 60", DataBase: "db0"}, Rules: &api.AuditRole{RedisRules: api.RedisRules{Version: 1}}})
	if err != nil || rep.Ok || !strings.Contains(rep.Error, "proxy") || rep.ExecutionState != "not_started" {
		t.Fatalf("proxy write accepted: %+v %v", rep, err)
	}
}
