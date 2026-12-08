package personal

import (
	"Yearning-go/src/handler/order/audit"
	"Yearning-go/src/lib/dbengine"
	"Yearning-go/src/model"
	"errors"
	"github.com/cookieY/yee/logger"
	"gorm.io/gorm"
	"time"
)

// autoTaskActor 自动任务写在流程明细里的操作者（与人工执行区分开）
const autoTaskActor = "AutoTask Robot"

// goAutoTask 自动任务后台执行:DML 提交请求不再同步等引擎 Exec(最长 5 分钟),
// 提交响应本就不依赖执行结果。goroutine 内兜 recover,panic 不至拖垮进程。
func goAutoTask(order *model.CoreSqlOrder, length int) {
	if order == nil || order.NeedsDBAInput || order.AssistantOrigin {
		return
	}
	go func() {
		defer func() {
			if r := recover(); r != nil {
				logger.DefaultLogger.Errorf("autoTask panic: %v", r)
			}
		}()
		autoTask(order, length)
	}()
}

func autoTask(order *model.CoreSqlOrder, length int) {
	if order == nil || order.NeedsDBAInput || order.AssistantOrigin {
		return
	}
	var autoTask model.CoreAutoTask
	var source model.CoreDataSource
	if err := model.DB().Model(model.CoreAutoTask{}).
		Where("source_id = ? and data_base =? and `table` =?", order.SourceId, order.DataBase, order.Table).
		First(&autoTask).Error; err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			logger.DefaultLogger.Error(err)
		}
		return
	}
	if err := model.DB().Model(model.CoreDataSource{}).Where("source_id =?", order.SourceId).First(&source).Error; err != nil {
		logger.DefaultLogger.Error(err)
		return
	}
	required, err := dbengine.For(source.DBType).RequiresDBAApproval(order.SQL)
	if err != nil {
		logger.DefaultLogger.Error(err)
		return
	}
	// High-risk orders retain the normal approval chain plus explicit DBA approval.
	if required || order.RequiresDBAApproval {
		return
	}

	// 自动任务与人工执行共用抢占、派发、明细落库及收尾。
	if !audit.ClaimExecution(order, model.OrderStatusAuditing) {
		return
	}
	oscAsync, err := audit.ExecuteWorkOrderWithLimit(order, autoTaskActor, uint32(autoTask.Affectrow))
	if !oscAsync {
		audit.FinalizeExecution(order.WorkId, err)
	}
	if err != nil {
		logger.DefaultLogger.Error(err)
		return
	}
	if oscAsync {
		return
	}
	if err := model.DB().Model(model.CoreSqlOrder{}).
		Where("work_id =? AND status =?", order.WorkId, model.OrderStatusFinished).
		Updates(map[string]any{"current_step": length, "execute_time": time.Now().Format("2006-01-02 15:04")}).Error; err != nil {
		logger.DefaultLogger.Error(err)
	}
}
