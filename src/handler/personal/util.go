package personal

import (
	"Yearning-go/src/handler/order/audit"
	"Yearning-go/src/lib/dbengine"
	"Yearning-go/src/model"
	"errors"
	"gorm.io/gorm"
)

func queueAutoTask(db *gorm.DB, order *model.CoreSqlOrder, length int) error {
	if order == nil || order.Type != 1 || order.NeedsDBAInput || order.AssistantOrigin {
		return nil
	}
	var autoTask model.CoreAutoTask
	var source model.CoreDataSource
	if err := db.Model(model.CoreAutoTask{}).
		Where("source_id = ? and data_base =? and `table` =?", order.SourceId, order.DataBase, order.Table).
		First(&autoTask).Error; err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		return nil
	}
	if autoTask.Status != 1 {
		return nil
	}
	if err := db.Model(model.CoreDataSource{}).Where("source_id =?", order.SourceId).First(&source).Error; err != nil {
		return err
	}
	required, err := dbengine.For(source.DBType).RequiresDBAApproval(order.SQL)
	if err != nil {
		return err
	}
	// High-risk orders retain the normal approval chain plus explicit DBA approval.
	if required || order.RequiresDBAApproval {
		return nil
	}

	// 自动任务与人工执行共用抢占、派发、明细落库及收尾。
	queued := *order
	queued.QueueStep = length
	return audit.QueueAutomaticOrder(db, &queued, uint32(autoTask.Affectrow))
}
