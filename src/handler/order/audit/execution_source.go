package audit

import (
	"engine/api"
	"errors"
	"fmt"

	"Yearning-go/src/model"
)

func checkExecutionSource(order *model.CoreSqlOrder) error {
	if order == nil || order.WorkId == "" {
		return errors.New("工单不存在")
	}
	var source model.CoreDataSource
	if err := workOrderDB().Where("source_id =?", order.SourceId).First(&source).Error; err != nil {
		return fmt.Errorf("读取工单数据源失败: %w", err)
	}
	return validateExecutionSource(order, &source)
}

func validateExecutionSource(order *model.CoreSqlOrder, source *model.CoreDataSource) error {
	if order == nil || source == nil {
		return errors.New("工单或数据源不存在")
	}
	if order.BatchId != "" {
		desc, ok := api.EngineByDBType(source.DBType)
		if !ok || source.IsQuery == 1 || model.IsTestEnvironment(source) || (order.ChangeEngine != "" && order.ChangeEngine != desc.Name) {
			return errors.New("项目数据源环境、用途或引擎已变化，请重新提单")
		}
	}
	if order.TestExempt && (!model.TestChangeExempt(source) || (order.Delay != "manual" && order.Delay != "none")) {
		return errors.New("数据源或执行条件已变化，请重新提单")
	}
	return nil
}
