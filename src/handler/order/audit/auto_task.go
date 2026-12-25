package audit

import (
	"errors"

	"Yearning-go/src/lib/dbengine"
	"Yearning-go/src/lib/vars"
	"Yearning-go/src/model"
	"gorm.io/gorm"
)

// MatchAutoTask is shared by submission and dispatch. No match means the normal
// approval path at submission, and a rejected automatic intent at dispatch.
func MatchAutoTask(db *gorm.DB, order *model.CoreSqlOrder) (*model.CoreAutoTask, error) {
	if order == nil || order.Type != vars.DML || order.TestExempt || order.AssistantOrigin ||
		order.NeedsDBAInput || order.RequiresDBAApproval || order.SourceId == "" || order.DataBase == "" || order.Table == "" {
		return nil, nil
	}
	var source model.CoreDataSource
	if err := db.Where("source_id = ?", order.SourceId).First(&source).Error; err != nil {
		return nil, err
	}
	if source.SourceId != order.SourceId || !dbengine.AutoTaskSource(&source) {
		return nil, nil
	}
	tp, ok := dbengine.AutoTaskType(&source, order)
	if !ok {
		return nil, nil
	}
	var task model.CoreAutoTask
	err := db.Where("source_id = ? AND data_base = ? AND `table` = ? AND tp = ?", order.SourceId, order.DataBase, order.Table, tp).First(&task).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// The metadata store may compare identifiers using a case-insensitive collation.
	if task.Status != 1 || task.Tp != tp || task.SourceId != order.SourceId ||
		task.DataBase != order.DataBase || task.Table != order.Table {
		return nil, nil
	}
	required, err := dbengine.For(source.DBType).RequiresDBAApproval(order.SQL)
	if err != nil || required {
		return nil, err
	}
	return &task, nil
}
