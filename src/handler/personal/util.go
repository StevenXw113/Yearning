package personal

import (
	"Yearning-go/src/handler/order/audit"
	"Yearning-go/src/model"
	"gorm.io/gorm"
)

func queueAutoTask(db *gorm.DB, order *model.CoreSqlOrder, length int) error {
	if order != nil && order.TestExempt {
		return audit.FinalizeTestSubmission(db, order)
	}
	autoTask, err := audit.MatchAutoTask(db, order)
	if err != nil || autoTask == nil {
		return err
	}

	// 自动任务与人工执行共用抢占、派发、明细落库及收尾。
	queued := *order
	queued.QueueStep = length
	return audit.QueueAutomaticOrder(db, &queued, uint32(autoTask.Affectrow))
}
