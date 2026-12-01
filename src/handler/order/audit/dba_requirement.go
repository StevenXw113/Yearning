package audit

import (
	"errors"
	"fmt"

	"Yearning-go/src/lib/dbengine"
	"Yearning-go/src/model"
)

// Reclassify stored orders so pre-existing orders cannot bypass the new baseline.
func ensureOrderDBARequirement(order *model.CoreSqlOrder) error {
	if order == nil || order.WorkId == "" {
		return errors.New("工单不存在")
	}
	var source model.CoreDataSource
	if err := workOrderDB().Where("source_id =?", order.SourceId).First(&source).Error; err != nil {
		return fmt.Errorf("读取 DBA 特批数据源失败: %w", err)
	}
	return syncDBARequirement(order, &source)
}

func syncDBARequirement(order *model.CoreSqlOrder, source *model.CoreDataSource) error {
	if order == nil || source == nil {
		return errors.New("工单或数据源不存在")
	}
	required, err := dbengine.For(source.DBType).RequiresDBAApproval(order.SQL)
	if err != nil {
		return fmt.Errorf("DBA 特批预检失败: %w", err)
	}
	if !required && !order.RequiresDBAApproval {
		return nil
	}
	// An approved status without complete evidence must be approved again.
	reset := !order.RequiresDBAApproval || order.DBAApprovalStatus == "approved" && !dbaApprovalSatisfied(order)
	if !reset {
		return nil
	}
	res := workOrderDB().Model(&model.CoreSqlOrder{}).
		Where("work_id =? AND source_id =? AND `sql` =? AND requires_dba_approval =? AND dba_approval_status =? AND dba_approver =? AND dba_approval_reason =?",
			order.WorkId, order.SourceId, order.SQL, order.RequiresDBAApproval, order.DBAApprovalStatus, order.DBAApprover, order.DBAApprovalReason).
		Updates(map[string]interface{}{
			"requires_dba_approval": true,
			"dba_approval_status":   "pending",
			"dba_approver":          "",
			"dba_approval_reason":   "",
			"dba_approval_time":     "",
		})
	if res.Error != nil {
		return fmt.Errorf("保存 DBA 特批要求失败: %w", res.Error)
	}
	if res.RowsAffected != 1 {
		return errors.New("DBA 特批状态已变化，请刷新后重试")
	}
	order.RequiresDBAApproval = true
	order.DBAApprovalStatus = "pending"
	order.DBAApprover = ""
	order.DBAApprovalReason = ""
	order.DBAApprovalTime = ""
	return nil
}
