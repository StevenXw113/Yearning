package dbengine

import (
	"Yearning-go/src/model"
	"engine/api"
	"testing"
)

func TestClassifyChange(t *testing.T) {
	for _, tt := range []struct {
		db                  int
		text                string
		kind                int
		category, operation string
	}{
		{0, "/* DROP TABLE x; */ UPDATE t SET v='; ALTER' WHERE id=1; DELETE FROM t WHERE id=2;", 1, "DATA", "UPDATE / DELETE"},
		{0, "ALTER TABLE t ADD COLUMN v int", 0, "SCHEMA", "ALTER TABLE"},
		{1, "WITH b AS (SELECT 1) UPDATE t SET a=1 WHERE id=1", 1, "DATA", "UPDATE"},
		{4, "CREATE TABLE sample(id int)", 0, "SCHEMA", "CREATE TABLE"},
		{2, `{"createIndexes":"orders","indexes":[{"key":{"id":1},"name":"idx_id"}]}`, 0, "SCHEMA", "createIndexes"},
		{2, `{"insert":"orders","documents":[{"v":1}]}`, 1, "DATA", "insert"},
		{3, "SET key value EX 60", 1, "DATA", "SET"},
	} {
		t.Run(tt.operation, func(t *testing.T) {
			src := &model.CoreDataSource{DBType: tt.db}
			desc, _ := api.EngineByDBType(tt.db)
			order := &model.CoreSqlOrder{SQL: tt.text, Type: tt.kind, ChangeSummary: model.ChangeSummary{ChangeEngine: "fake", ChangeCategory: "fake", ChangeOperation: "fake"}}
			if err := BindChange(order, src); err != nil || order.ChangeEngine != desc.Name || order.ChangeCategory != tt.category || order.ChangeOperation != tt.operation {
				t.Fatalf("summary=%+v err=%v", order.ChangeSummary, err)
			}
			order.Type = 1 - tt.kind
			if err := BindChange(order, src); err == nil {
				t.Fatal("accepted wrong permission type")
			}
		})
	}
	for _, tc := range []struct {
		db   int
		text string
	}{
		{0, "ALTER TABLE t ADD a INT;UPDATE t SET a=1"}, {0, "SELECT 1"}, {0, "-- comment"}, {1, "UPDATE x SET y=1;CREATE TABLE t(id INT)"}, {2, `{"find":"orders"}`}, {2, "invalid"}, {3, "GET key"}, {3, "FLUSHALL"}, {77, "DELETE FROM x"},
	} {
		if _, err := ClassifyChange(&model.CoreDataSource{DBType: tc.db}, tc.text); err == nil {
			t.Errorf("accepted %s", tc.text)
		}
	}
}

func TestClassifyHBaseUsesDedicatedProfile(t *testing.T) {
	for _, access := range []string{"", "dml", "ddl", "admin"} {
		cfg := &api.HBaseConnectionConfig{Access: access, Address: "localhost", Port: 19191, Namespace: "demo", ProbeTable: "probe", Transport: "buffered", Protocol: "binary", AuthMode: "simple"}
		if access == "admin" {
			cfg.Transport, cfg.Protocol, cfg.ClusterID, cfg.ProbeTable = "mtls", "admin-v1", "cluster", ""
		}
		src := &model.CoreDataSource{DBType: model.DBTypeHBase, EnvironmentTag: "test", RuleId: 1, FlowID: 2, Connection: &api.ConnectionConfig{Kind: "hbase", HBase: cfg}}
		if access == "" {
			src.IsQuery = 1
		}
		for _, tc := range []struct {
			profile, op, category string
			kind                  int
		}{{"dml", "put", "DATA", 1}, {"ddl", "add_family", "SCHEMA", 0}, {"admin", "drop_table", "ADMIN", 0}} {
			change, err := ClassifyChange(src, `{"op":"`+tc.op+`"}`)
			if tc.profile != access {
				if err == nil {
					t.Fatalf("%s accepted %s", access, tc.op)
				}
				continue
			}
			if err != nil || change.Type != tc.kind || change.ChangeCategory != tc.category || change.ChangeOperation != tc.op {
				t.Fatalf("%s: %+v %v", access, change, err)
			}
		}
	}
}
