package server

import (
	"context"
	"engine/api"
	"testing"
)

func TestDatasourceContractRejectsUnknownVersionBeforeConnecting(t *testing.T) {
	e := NewEngine()
	source := &api.DataSource{Kind: "mysql", Ip: "must-not-connect.invalid", Port: 3306}
	for _, version := range []int{0, -1, api.DataSourceContractVersion + 1} {
		if rep := e.Source(context.Background(), &api.SourceRequest{Version: version, Source: source, Operation: api.SourceTest}); rep.Ok || rep.Error == "" {
			t.Fatal("Source accepted an unsupported contract")
		}
		if rep, err := e.Read(context.Background(), &api.ReadRequest{Version: version, Source: source, Actor: "fixture", SQL: "SELECT 1", RuleSet: &api.AuditRole{}}); err != nil || rep.Ok || rep.Error == "" {
			t.Fatal("Read accepted an unsupported contract")
		}
		if rep := e.OSC(context.Background(), &api.OSCRequest{Version: version, Operation: "status", JobID: "fixture"}); rep.Ok || rep.Error == "" {
			t.Fatal("OSC accepted an unsupported contract")
		}
	}
}

func TestReadRequiresActorAndRulesBeforeConnecting(t *testing.T) {
	e := NewEngine()
	for _, request := range []*api.ReadRequest{
		{Version: 1, SQL: "SELECT 1", Source: &api.DataSource{Kind: "mysql"}, RuleSet: &api.AuditRole{}},
		{Version: 1, SQL: "SELECT 1", Source: &api.DataSource{Kind: "mysql"}, Actor: "fixture"},
	} {
		if rep, err := e.Read(context.Background(), request); err != nil || rep.Ok || rep.Error == "" {
			t.Fatal("Read accepted an unbound query")
		}
	}
}
