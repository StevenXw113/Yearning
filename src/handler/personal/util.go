package personal

import (
	"Yearning-go/src/engine"
	"Yearning-go/src/handler/order/audit"
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/calls"
	"Yearning-go/src/lib/dbengine"
	"Yearning-go/src/lib/enc"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/model"
	"context"
	"engine/api"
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

	// 非 MySQL 必须复用统一执行链路，先持久化 guard，再执行并保存 outcome。
	if source.DBType != 0 {
		if _, err := audit.ExecuteWorkOrderWithLimit(order, autoTaskActor, uint32(autoTask.Affectrow)); err != nil {
			logger.DefaultLogger.Error(err)
			return
		}
		// 流程明细已由 ExecuteWorkOrder 写入；成功后关闭审批入口，避免再次执行。
		model.DB().Model(model.CoreSqlOrder{}).Where("work_id =?", order.WorkId).
			Updates(&model.CoreSqlOrder{CurrentStep: length, Status: 1, ExecuteTime: time.Now().Format("2006-01-02 15:04")})
		return
	}
	rule, err := factory.CheckDataSourceRule(source.RuleId)
	if err != nil || rule == nil {
		logger.DefaultLogger.Error(err)
		return
	}
	p := enc.Decrypt(model.C.General.SecretKey, source.Password)
	if p == "" {
		logger.DefaultLogger.Error(i18n.DefaultLang.Load(i18n.ER_KEY_DECRYPTION_FAILED))
		return
	}
	var isCall bool
	client, err := calls.Client()
	if err != nil {
		logger.DefaultLogger.Error(err)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	rep, err := client.Exec(ctx, &api.ExecRequest{
		Order:   calls.OrderToAPI(order),
		RuleSet: engine.AuditRoleToAPI(rule),
		Source: &api.DataSource{
			SourceID:   source.SourceId,
			Connection: source.Connection,
			Ip:         source.IP,
			Port:       int32(source.Port),
			Username:   source.Username,
			Password:   p,
			Ca:         source.CAFile,
			Cert:       source.Cert,
			Key:        source.KeyFile,
			Kind:       calls.DataSourceKind(source.DBType),
			AuthDb:     source.AuthDatabase,
		},
		MaxAffectRows: uint32(autoTask.Affectrow),
	})
	if err != nil {
		logger.DefaultLogger.Error(err)
		return
	}
	isCall = rep != nil && rep.Ok
	if isCall {
		model.DB().Create(&model.CoreWorkflowDetail{
			WorkId:   order.WorkId,
			Username: autoTaskActor,
			Time:     time.Now().Format("2006-01-02 15:04"),
			Action:   i18n.DefaultLang.Load(i18n.ORDER_EXECUTE_STATE),
		})
		// 同上：SQL 已在提交时执行，工单直接置完成，防止后续审批通过时重复执行
		model.DB().Model(model.CoreSqlOrder{}).Where("work_id =?", order.WorkId).
			Updates(&model.CoreSqlOrder{CurrentStep: length, Status: 1, ExecuteTime: time.Now().Format("2006-01-02 15:04")})
	}

}
