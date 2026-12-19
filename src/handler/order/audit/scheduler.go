package audit

import (
	"Yearning-go/src/model"
	"Yearning-go/src/scheduler"
	"context"
	"engine/governance"
	"errors"
	"gorm.io/gorm"
	"sync"
	"sync/atomic"
	"time"
)

// One runtime per primary term. Configure it before starting any producers.
type orderRuntime struct {
	*scheduler.Queue
	ctx     context.Context
	osc     sync.WaitGroup
	running sync.Map // work ID -> remote OSC polling handle
	cursor  atomic.Uint64
}

func newRuntime(ctx context.Context, config governance.Config) *orderRuntime {
	return &orderRuntime{Queue: scheduler.New(func() *gorm.DB { return workOrderDB() }, config), ctx: ctx}
}

var orders = newRuntime(context.Background(), governance.Defaults())

func ConfigureAdmission(ctx context.Context, config governance.Config) {
	orders = newRuntime(ctx, config)
}

func RecoverExecutionQueue(ctx context.Context) error { return orders.Recover(ctx) }

func RunExecutionQueue(ctx context.Context) {
	orders.Run(ctx, dispatchOrder)
	orders.osc.Wait()
}

func dispatchOrder(ctx context.Context, order *model.CoreSqlOrder) (bool, error) {
	if order.QueueActor == "AutoTask Robot" {
		if err := validateQueuedAutoTask(order); err != nil {
			return false, err
		}
	}
	return executeAdmittedOrder(ctx, order, order.QueueActor, order.QueueLimit, model.OrderStatusWaiting)
}

// QueueOrder commits the intent and its audit together, before any engine call.
func QueueOrder(order *model.CoreSqlOrder, actor string, limit uint32, after string, from ...int) error {
	if order == nil || order.WorkId == "" || actor == "" || len(from) == 0 {
		return errors.New("无效执行请求")
	}
	if actor != "DelayScheduler" && actor != "AutoTask Robot" && !workOrderPermission(order.WorkId, actor) {
		return errors.New("工单操作权限已变化，禁止排队")
	}
	if err := checkPreparedSQL(order); err != nil {
		return err
	}
	if err := ensureOrderDBARequirement(order); err != nil {
		return err
	}
	if !dbaApprovalSatisfied(order) {
		return errors.New("高危操作尚未完成 DBA 特批")
	}
	if after != "" {
		if _, err := time.ParseInLocation("2006-01-02 15:04", after, time.Local); err != nil {
			return errors.New("定时执行时间无效")
		}
	}
	return workOrderDB().Transaction(func(tx *gorm.DB) error { return orders.EnqueueTx(tx, order, actor, limit, after, from...) })
}

// QueueAutomaticOrder participates in the submission transaction, so a crash
// cannot commit an automatic order while losing its execution intent.
func QueueAutomaticOrder(db *gorm.DB, order *model.CoreSqlOrder, limit uint32) error {
	return db.Transaction(func(tx *gorm.DB) error {
		return orders.EnqueueTx(tx, order, "AutoTask Robot", limit, "", model.OrderStatusAuditing)
	})
}

func validateQueuedAutoTask(order *model.CoreSqlOrder) error {
	var task model.CoreAutoTask
	if order.AssistantOrigin || order.NeedsDBAInput || order.RequiresDBAApproval {
		return errors.New("自动任务不允许执行该工单")
	}
	if err := workOrderDB().Where("source_id = ? AND data_base = ? AND `table` = ?", order.SourceId, order.DataBase, order.Table).First(&task).Error; err != nil {
		return errors.New("自动任务配置已撤销")
	}
	if task.Status != 1 {
		return errors.New("自动任务配置已停用")
	}
	if task.Affectrow > 0 && (order.QueueLimit == 0 || uint32(task.Affectrow) < order.QueueLimit) {
		order.QueueLimit = uint32(task.Affectrow)
	}
	return nil
}
