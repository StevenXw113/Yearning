package server

import (
	"context"
	"strings"
	"testing"

	"engine/api"
	"engine/internal/sqltext"
)

func TestDorisRuleLevels(t *testing.T) {
	for _, tc := range []struct {
		level, action string
		recordLevel   uint32
	}{
		{"", "OBSERVE", 3},
		{"error", "DENY", 1},
		{"warn", "WARN", 2},
		{"observe", "OBSERVE", 3},
	} {
		t.Run(tc.level, func(t *testing.T) {
			req := dorisReq(`CREATE TABLE rule_level_probe (id INT, v INT SUM) AGGREGATE KEY(id) DISTRIBUTED BY HASH(id) BUCKETS 1 PROPERTIES("replication_num"="1")`)
			req.RuleSet.DorisKeyModel = true
			if tc.level != "" {
				req.RuleSet.RuleLevels = map[string]string{"DorisKeyModel": tc.level}
			}
			reply := checkDorisConnection(t.Context(), req, nil, sqltext.Options{Dialect: sqltext.MySQL})
			if len(reply.Records) != 1 || reply.Records[0].Level != tc.recordLevel {
				t.Fatalf("unexpected rule level: %+v", reply)
			}
			for _, finding := range reply.Records[0].DorisFindings {
				if finding.RuleID == "DorisKeyModel" {
					if finding.Action != tc.action {
						t.Fatalf("action = %s, want %s", finding.Action, tc.action)
					}
					return
				}
			}
			t.Fatal("missing aggregation model finding")
		})
	}
}

func TestDorisObservationPreservesHigherSeverity(t *testing.T) {
	for _, action := range []string{"DENY", "WARN", "REQUIRE_APPROVAL"} {
		var record api.Record
		addDorisFinding(&record, dorisHit("first", "HIGH", action, "first"))
		level, status := record.Level, record.Status
		addDorisFinding(&record, dorisHit("second", "LOW", "OBSERVE", "second"))
		if record.Level != level || record.Status != status {
			t.Fatalf("observation downgraded %s: %+v", action, record)
		}
	}
}

// dorisReq 构造 Doris 审核请求。
func dorisReq(sql string) *api.CheckRequest {
	return &api.CheckRequest{
		Sql:     sql,
		RuleSet: &api.AuditRole{},
		Source:  &api.DataSource{Kind: "doris"},
	}
}

// TestCheckDorisMixedOrderRoutesPerStatement 回归：Doris 审核此前按「整单首句是否
// CREATE TABLE」路由，混合工单（DML + Doris 建表 DDL）会被 MySQL 拆分器整单误报
// 语法错误。现在逐条语句路由，与 exec_doris 的切分一致。
func TestCheckDorisMixedOrderRoutesPerStatement(t *testing.T) {
	_, src := nativeTestDB(t, "mysql")
	src.Kind = "doris"
	sql := "INSERT INTO t (id) VALUES (1);\n" +
		"CREATE TABLE `db`.`t2` (id INT) DUPLICATE KEY(id) DISTRIBUTED BY HASH(id) BUCKETS 10 PROPERTIES(\"replication_num\" = \"1\")"
	req := dorisReq(sql)
	req.Source, req.Schema = src, "native_audit"
	rep, err := testEngine().Check(context.Background(), req)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if !rep.Ok {
		t.Fatalf("混合工单应整体通过: %+v", rep)
	}
	if len(rep.Records) != 3 || !rep.Records[2].RequiresDBAApproval || rep.Records[2].Level != 1 || rep.Records[2].RuleID != "doris.write.model" {
		t.Fatalf("DML + DDL 应有两条语句记录及一条 DBA 特批记录: %+v", rep)
	}
	if strings.Contains(rep.Records[0].Error, "语法错误") {
		t.Fatalf("DML 部分不应报语法错误: %+v", rep.Records[0])
	}
	if !strings.Contains(strings.ToUpper(rep.Records[1].Sql), "CREATE TABLE") {
		t.Fatalf("第二条记录应是建表语句: %+v", rep.Records[1])
	}
	if rep.Records[1].Level != 0 || rep.Records[1].Error != "" {
		t.Fatalf("符合规范的建表应通过: %+v", rep.Records[1])
	}
}
