package dbengine

import (
	"slices"
	"testing"

	"Yearning-go/src/lib/calls"
	"Yearning-go/src/model"
	"engine/api"
)

func TestHBaseSourcePolicy(t *testing.T) {
	s := model.CoreDataSource{DBType: model.DBTypeHBase, IsQuery: 1, EnvironmentTag: "test", Connection: &api.ConnectionConfig{Kind: "hbase", HBase: &api.HBaseConnectionConfig{Address: "localhost", Port: 9090, Namespace: "demo", ProbeTable: "events", Transport: "buffered", Protocol: "binary", AuthMode: "simple"}}}
	e := For(s.DBType)
	if err := e.ValidateConnection(&s); err != nil {
		t.Fatal(err)
	}
	if wire, err := calls.DataSourceToAPI(&s); err != nil || wire.Kind != "hbase" {
		t.Fatal(err)
	}
	if !slices.Contains(DMLTypes(), s.DBType) || !slices.Contains(DDLTypes(), s.DBType) || !e.Policy().ApprovalBinding || e.Policy().Retry != RetryByEvidence || e.SupportsRuleDefinition() || e.ValidateChange(&s, "put", 0) == nil {
		t.Fatal("unexpected write or ruleset support")
	}
	for _, edit := range []func(*model.CoreDataSource){func(p *model.CoreDataSource) { p.EnvironmentTag = "prod" }, func(p *model.CoreDataSource) { p.IsProduction = true }, func(p *model.CoreDataSource) { p.IsQuery = 2 }, func(p *model.CoreDataSource) { p.Username = "foo" }} {
		invalid := s
		edit(&invalid)
		if e.ValidateConnection(&invalid) == nil {
			t.Error("invalid source accepted")
		}
		if _, err := calls.DataSourceToAPI(&invalid); err == nil {
			t.Error("invalid source dispatched")
		}
	}
}

func TestHBaseChangeProfiles(t *testing.T) {
	for access, kind := range map[string]int{"ddl": 0, "dml": 1} {
		s := model.CoreDataSource{DBType: model.DBTypeHBase, EnvironmentTag: "test", RuleId: 1, FlowID: 2, Connection: &api.ConnectionConfig{Kind: "hbase", HBase: &api.HBaseConnectionConfig{Access: access, Address: "localhost", Port: 19191, Namespace: "demo", ProbeTable: "probe", Transport: "buffered", Protocol: "binary", AuthMode: "simple"}}}
		e := For(s.DBType)
		if err := e.ValidateChange(&s, "", kind); err != nil {
			t.Fatal(err)
		}
		if e.ValidateChange(&s, "", 1-kind) == nil {
			t.Fatal("wrong order type")
		}
		if required, err := e.RequiresDBAApproval(""); !required || err != nil {
			t.Fatal("missing mandatory DBA")
		}
		s.FlowID = 0
		if _, err := calls.DataSourceToAPI(&s); err != nil {
			t.Fatalf("test must not require a template: %v", err)
		}
		for _, modify := range []func(*model.CoreDataSource){func(s *model.CoreDataSource) { s.RuleId = 0 }, func(s *model.CoreDataSource) { s.IsQuery = 1 }, func(s *model.CoreDataSource) { s.IsQuery = 2 }, func(s *model.CoreDataSource) { s.IsProduction = true }} {
			invalid := s
			modify(&invalid)
			if _, err := calls.DataSourceToAPI(&invalid); err == nil {
				t.Error("accepted invalid change source")
			}
		}
	}
}

func TestHBaseProductionAdmin(t *testing.T) {
	cfg := &api.HBaseConnectionConfig{Access: "admin", Address: "gateway.test", Port: 9443, Namespace: "demo", Transport: "mtls", AuthMode: "kerberos", Protocol: "admin-v1", ClusterID: "cluster-id"}
	source := model.CoreDataSource{DBType: model.DBTypeHBase, RuleId: 1, FlowID: 1, IsProduction: true, EnvironmentTag: "production", Connection: &api.ConnectionConfig{Kind: "hbase", HBase: cfg}}
	unbound := source
	unbound.FlowID = 0
	if _, err := calls.DataSourceToAPI(&unbound); err == nil {
		t.Fatal("production requires an approval template")
	}
	wire, err := calls.DataSourceToAPI(&source)
	if err != nil || !wire.Production || !cfg.Accepts(0) || cfg.Accepts(1) {
		t.Fatal(err)
	}
	for _, edit := range []func(*api.HBaseConnectionConfig){func(c *api.HBaseConnectionConfig) { c.Transport = "buffered" }, func(c *api.HBaseConnectionConfig) { c.ClusterID = "" }, func(c *api.HBaseConnectionConfig) { c.AuthMode = "simple" }, func(c *api.HBaseConnectionConfig) { c.Protocol = "binary" }, func(c *api.HBaseConnectionConfig) { c.ProbeTable = "table" }} {
		bad := *cfg
		edit(&bad)
		source.Connection.HBase = &bad
		if _, err := calls.DataSourceToAPI(&source); err == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
}
