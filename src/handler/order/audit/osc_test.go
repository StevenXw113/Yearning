package audit

import (
	"engine/api"
	"testing"

	"Yearning-go/src/model"
)

func TestCheckAlterRecordsDBABaseline(t *testing.T) {
	baseline := &api.Record{Level: 1, RequiresDBAApproval: true, Error: "DBA 特批"}
	ordinary := &api.Record{Level: 1, Error: "索引规范"}
	approved := model.CoreSqlOrder{
		RequiresDBAApproval: true,
		DBAApprovalStatus:   "approved",
		DBAApprover:         "dba",
		DBAApprovalReason:   "已核实变更影响",
	}
	for _, tc := range []struct {
		name    string
		order   model.CoreSqlOrder
		records []*api.Record
		want    bool
	}{
		{"待特批", model.CoreSqlOrder{RequiresDBAApproval: true, DBAApprovalStatus: "pending"}, []*api.Record{baseline}, false},
		{"完整特批", approved, []*api.Record{baseline}, true},
		{"缺审批人", model.CoreSqlOrder{RequiresDBAApproval: true, DBAApprovalStatus: "approved", DBAApprovalReason: "reviewed"}, []*api.Record{baseline}, false},
		{"缺理由", model.CoreSqlOrder{RequiresDBAApproval: true, DBAApprovalStatus: "approved", DBAApprover: "dba"}, []*api.Record{baseline}, false},
		{"未标记特批", model.CoreSqlOrder{DBAApprovalStatus: "approved", DBAApprover: "dba", DBAApprovalReason: "reviewed"}, []*api.Record{baseline}, false},
		{"特批不豁免普通阻断", approved, []*api.Record{baseline, ordinary}, false},
		{"警告观察通过", approved, []*api.Record{nil, {Level: 0}, {Level: 2}, {Level: 3}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, reason := checkAlterRecords(&tc.order, tc.records)
			if got != tc.want || !got && reason == "" {
				t.Fatalf("checkAlterRecords() = %v, %q; want %v", got, reason, tc.want)
			}
		})
	}
}
