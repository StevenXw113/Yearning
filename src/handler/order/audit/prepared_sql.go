package audit

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"Yearning-go/src/handler/common"
	"Yearning-go/src/model"
	"gorm.io/gorm"
)

func checkPreparedSQL(order *model.CoreSqlOrder) error {
	if order == nil {
		return errors.New("工单不存在")
	}
	if !order.NeedsDBAInput {
		return nil
	}
	if !order.SQLReady || order.SQLRevision == 0 || strings.TrimSpace(order.SQLPreparedBy) == "" {
		return errors.New("示例 SQL 尚未由 DBA 补充真实数据，不能执行或标记完成")
	}
	if order.SQLApprovedRevision != order.SQLRevision {
		return errors.New("当前 SQL 修订版本尚未完成最终审批")
	}
	return nil
}

// finishExampleApproval confirms exactly the version reviewed, independently of its preparer.
func finishExampleApproval(order *model.CoreSqlOrder, approver string, step int) common.Resp {
	if order.SQLReady && (order.SQLRevision == 0 || strings.TrimSpace(order.SQLPreparedBy) == "" || order.SQLPreparedBy == approver) {
		return common.ERR_COMMON_TEXT_MESSAGE("SQL 修订人不能进行最终审批，请由审批链中的其他审批人确认")
	}
	err := workOrderDB().Transaction(func(tx *gorm.DB) error {
		updates := map[string]interface{}{"status": model.OrderStatusWaiting, "delay": "manual"}
		action := "示例 SQL 审批通过，等待 DBA 补充真实 SQL"
		if order.SQLReady {
			updates["sql_approved_revision"] = order.SQLRevision
			action = fmt.Sprintf("最终审批确认 SQL 修订版本 v%d，等待人工执行", order.SQLRevision)
		}
		res := tx.Model(&model.CoreSqlOrder{}).
			Where("work_id = ? AND status = ? AND current_step = ? AND needs_dba_input = true AND sql_ready = ? AND sql_revision = ? AND sql_prepared_by = ? AND `sql` = ?", order.WorkId, model.OrderStatusAuditing, step, order.SQLReady, order.SQLRevision, order.SQLPreparedBy, order.SQL).
			Updates(updates)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return errors.New("工单内容、审批层级或修订版本已变化，请刷新后重新审批")
		}
		return tx.Create(&model.CoreWorkflowDetail{
			WorkId: order.WorkId, Username: approver, Time: time.Now().Format("2006-01-02 15:04"), Action: action,
		}).Error
	})
	if err != nil {
		return common.ERR_COMMON_MESSAGE(err)
	}
	if !order.SQLReady {
		return common.SuccessPayLoadToMessage("示例审批通过，等待 DBA 补充真实 SQL")
	}
	return common.SuccessPayLoadToMessage("当前 SQL 版本审批通过，等待人工执行")
}
