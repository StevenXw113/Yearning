package personal

import (
	"engine/dba"
	"errors"
	"strings"

	"Yearning-go/src/lib/dbengine"
	"Yearning-go/src/model"
	"gorm.io/gorm"
)

func initializeSQLPreparation(order *model.CoreSqlOrder, source *model.CoreDataSource) error {
	// Readiness and approval evidence are only written by the persisted revision workflow.
	order.SQLReady, order.SQLRevision, order.SQLApprovedRevision = false, 0, 0
	order.SQLPreparedBy = ""
	order.ExecutionAuthorization = nil
	if !order.NeedsDBAInput {
		return nil
	}
	switch dbengine.For(source.DBType).Kind() {
	case "mysql", "postgres", "doris":
	default:
		return errors.New("仅 SQL 数据源支持示例 SQL 补充流程")
	}
	if strings.TrimSpace(order.SQL) == "" {
		return errors.New("示例 SQL 不能为空")
	}
	if err := dba.ValidateSQLOrderType(dbengine.For(source.DBType).Kind(), order.SQL, order.Type); err != nil {
		return err
	}
	order.Delay = "manual"
	return nil
}

func insertExampleSQLRevision(tx *gorm.DB, order *model.CoreSqlOrder) error {
	if !order.NeedsDBAInput {
		return nil
	}
	return tx.Create(&model.CoreSqlRevision{
		WorkId: order.WorkId, Version: 0, SQL: order.SQL, Username: order.Username,
		Reason: "开发提交的示例 SQL，尚不可执行", Time: order.Date,
	}).Error
}
