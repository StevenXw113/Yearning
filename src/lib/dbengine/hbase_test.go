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
	if slices.Contains(DMLTypes(), s.DBType) || slices.Contains(DDLTypes(), s.DBType) || e.Policy().Retry != RetryUnsupported || e.SupportsRuleDefinition() || e.ValidateChange(&s, "put", 0) == nil {
		t.Fatal("unexpected write or ruleset support")
	}
	for _, edit := range []func(*model.CoreDataSource){func(p *model.CoreDataSource) { p.EnvironmentTag = "prod" }, func(p *model.CoreDataSource) { p.IsProduction = true }, func(p *model.CoreDataSource) { p.IsQuery = 2 }, func(p *model.CoreDataSource) { p.RuleId = 1 }, func(p *model.CoreDataSource) { p.Username = "foo" }} {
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
