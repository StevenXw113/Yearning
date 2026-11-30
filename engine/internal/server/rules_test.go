package server

import (
	"engine/api"
	"engine/internal/sqltext"
	"testing"
)

// auditRoleAllOn 返回所有规则开关都打开的 AuditRole：
// 覆盖"强制/检查 X"类规则（开启即生效）。
func auditRoleAllOn() *api.AuditRole {
	return &api.AuditRole{
		DmlAllowLimitStmt:              true,
		DmlInsertColumns:               true,
		DmlMaxInsertRows:               10,
		DmlWhere:                       true,
		DmlWhereExprValueIsNull:        true,
		DmlOrder:                       true,
		DmlInsertMustExplicitly:        true,
		DdlEnablePrimaryKey:            true,
		DdlCheckTableComment:           true,
		DdlCheckColumnComment:          true,
		DdlCheckColumnNullable:         true,
		DdlCheckColumnDefault:          true,
		DdlEnableAutoincrementInit:     true,
		DdlEnableAutoincrementUnsigned: true,
		DdlEnableDropTable:             true,
		DdlEnableDropDatabase:          true,
		DdlIndexNameSpec:               true,
		DdlMaxKeyParts:                 10,
		DdlMaxKey:                      10,
		DdlMaxCharLength:               10,
		MaxTableNameLen:                64,
		SupportCharset:                 "utf8mb4",
		SupportCollation:               "utf8mb4_general_ci",
		CheckIdentifier:                true,
		MustHaveColumns:                "id",
		DdlAllowColumnType:             true,
		DdlAllowPriNotInt:              true,
		DdlAllowMultiAlter:             true,
		DdlEnableForeignKey:            true,
		DdlTablePrefix:                 "app_",
		DdlAllowChangeColumnPosition:   true,
		DdlCheckFloatDouble:            true,
		AllowCreateView:                true,
		AllowCreatePartition:           true,
		AllowSpecialType:               true,
	}
}

func TestReviewRuleMapping(t *testing.T) {
	seen := map[string]bool{}
	for name, role := range map[string]*api.AuditRole{"on": auditRoleAllOn(), "off": {}} {
		caseSeen := map[string]bool{}
		for _, r := range reviewRules(role, sqltext.MySQL).all() {
			if r.Key == "" || r.Type == "" || caseSeen[r.Type] {
				t.Errorf("%s invalid or duplicate rule: %+v", name, r)
			}
			caseSeen[r.Type] = true
			seen[r.Type] = true
		}
	}
	if len(seen) != 28 {
		t.Fatalf("expected 28 mapped policies, got %d", len(seen))
	}
}
