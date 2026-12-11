package audit

import (
	"Yearning-go/src/model"
	"testing"
)

// isAuditor 必须是整名精确匹配：原实现的子串匹配（strings.Contains(拼接串, user)）
// 会让用户名恰好是他人审批人子串的人越权通过审批校验。
func TestIsAuditor(t *testing.T) {
	cases := []struct {
		name     string
		auditors []string
		user     string
		want     bool
	}{
		{"命中", []string{"alice", "bob"}, "bob", true},
		{"未命中", []string{"alice", "bob"}, "carol", false},
		{"用户名是审批人前缀", []string{"liming"}, "li", false},
		{"用户名是审批人子串", []string{"liming"}, "min", false},
		{"空格容错", []string{" alice "}, "alice", true},
		{"空审批人列表", nil, "alice", false},
		{"占位文案不匹配真实用户", []string{"提交人"}, "alice", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := isAuditor(c.auditors, c.user); got != c.want {
				t.Fatalf("isAuditor(%v, %q) = %v, want %v", c.auditors, c.user, got, c.want)
			}
		})
	}
}

func TestDBAApprovalSatisfied(t *testing.T) {
	cases := []struct {
		name  string
		order model.CoreSqlOrder
		want  bool
	}{
		{"plain", model.CoreSqlOrder{}, true},
		{"dba not required", model.CoreSqlOrder{RequiresDBAApproval: false, DBAApprovalStatus: "pending"}, true},
		{"dba pending", model.CoreSqlOrder{RequiresDBAApproval: true, DBAApprovalStatus: "pending"}, false},
		{"dba rejected", model.CoreSqlOrder{RequiresDBAApproval: true, DBAApprovalStatus: "rejected"}, false},
		{"dba incomplete", model.CoreSqlOrder{RequiresDBAApproval: true, DBAApprovalStatus: "approved"}, false},
		{"dba blank approver", model.CoreSqlOrder{RequiresDBAApproval: true, DBAApprovalStatus: "approved", DBAApprover: " ", DBAApprovalReason: "reason"}, false},
		{"dba blank reason", model.CoreSqlOrder{RequiresDBAApproval: true, DBAApprovalStatus: "approved", DBAApprover: "dba", DBAApprovalReason: " "}, false},
		{"dba approved", model.CoreSqlOrder{RequiresDBAApproval: true, DBAApprovalStatus: "approved", DBAApprover: "dba", DBAApprovalReason: "reason"}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := dbaApprovalSatisfied(&c.order); got != c.want {
				t.Fatalf("dbaApprovalSatisfied() = %v, want %v", got, c.want)
			}
		})
	}
}
