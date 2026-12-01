package personal

import (
	"errors"
	"strings"
	"testing"

	"Yearning-go/src/model"
)

func TestQueryAuditUnavailable(t *testing.T) {
	err := errors.New("engine down")

	note, blocked := queryAuditUnavailable(false, "规则集加载失败", err)
	if blocked != nil || !strings.Contains(note, "未做查询侧规则审核") {
		t.Fatalf("非生产环境应留痕放行: note=%q blocked=%v", note, blocked)
	}

	_, blocked = queryAuditUnavailable(true, "规则集加载失败", err)
	if blocked == nil || !strings.Contains(blocked.Error(), "已阻断查询") {
		t.Fatalf("生产环境应 fail-closed: %v", blocked)
	}

	if note, blocked = queryAuditUnavailable(true, "规则集加载失败", nil); blocked != nil || note != "" {
		t.Fatalf("无错误不应返回阻断: note=%q blocked=%v", note, blocked)
	}
}

func TestMarkDBAApproval(t *testing.T) {
	order := &model.CoreSqlOrder{SQL: `{"drop":"users"}`}
	if err := markDBAApproval(order, model.DBTypeMongoDB); err != nil {
		t.Fatalf("markDBAApproval(drop) error = %v", err)
	}
	if !order.RequiresDBAApproval || order.DBAApprovalStatus != "pending" {
		t.Fatalf("dropCollection 应标记 DBA 特批: %#v", order)
	}

	normal := &model.CoreSqlOrder{SQL: `{"createIndexes":"users","indexes":[{"name":"x_1","key":{"x":1}}]}`}
	if err := markDBAApproval(normal, model.DBTypeMongoDB); err != nil {
		t.Fatalf("markDBAApproval(createIndexes) error = %v", err)
	}
	if normal.RequiresDBAApproval || normal.DBAApprovalStatus != "" {
		t.Fatalf("普通命令不应标记 DBA 特批: %#v", normal)
	}

	invalid := &model.CoreSqlOrder{SQL: "bad"}
	if err := markDBAApproval(invalid, model.DBTypeMongoDB); err == nil {
		t.Fatal("非法 Mongo 命令应报错")
	}
}

func TestMarkDBAApprovalAcrossEngines(t *testing.T) {
	for _, tc := range []struct {
		kind     int
		sql      string
		required bool
	}{
		{0, "DROP TABLE orders", true},
		{model.DBTypePostgreSQL, "TRUNCATE TABLE orders", true},
		{model.DBTypeDoris, "ALTER TABLE orders DROP COLUMN amount", true},
		{model.DBTypeRedis, "RENAME source target", true},
		{0, "ALTER TABLE orders ADD INDEX idx_amount(amount)", false},
		{model.DBTypePostgreSQL, "COMMENT ON TABLE orders IS 'orders'", false},
		{model.DBTypeMongoDB, `{"createIndexes":"orders","indexes":[{"key":{"id":1},"name":"idx_id"}]}`, false},
		{model.DBTypeRedis, "SET orders:1 value EX 60", false},
	} {
		t.Run(tc.sql, func(t *testing.T) {
			order := &model.CoreSqlOrder{SQL: tc.sql, RequiresDBAApproval: true, DBAApprovalStatus: "approved", DBAApprover: "forged", DBAApprovalReason: "forged", DBAApprovalTime: "forged"}
			if err := markDBAApproval(order, tc.kind); err != nil {
				t.Fatal(err)
			}
			if order.RequiresDBAApproval != tc.required {
				t.Fatalf("requires=%v want=%v", order.RequiresDBAApproval, tc.required)
			}
			if tc.required && order.DBAApprovalStatus != "pending" {
				t.Fatalf("not pending: %+v", order)
			}
			if !tc.required && order.DBAApprovalStatus != "" {
				t.Fatalf("ordinary rule gained approval: %+v", order)
			}
			if order.DBAApprover != "" || order.DBAApprovalReason != "" || order.DBAApprovalTime != "" {
				t.Fatal("client-supplied approval survived submission")
			}
		})
	}
}
