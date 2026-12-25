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
	if len(from) == 0 {
		return errors.New("无效执行请求")
	}
	if err := validateQueueRequest(order, actor, after); err != nil {
		return err
	}
	return workOrderDB().Transaction(func(tx *gorm.DB) error { return orders.EnqueueTx(tx, order, actor, limit, after, from...) })
}

const queueMinute = "2006-01-02 15:04"

// Browser selections include a timezone. The existing queue compares server-local minutes.
func executionTime(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil && t.Second() == 0 && t.Nanosecond() == 0 {
		return t.Local().Format(queueMinute), nil
	}
	if t, err := time.ParseInLocation(queueMinute, raw, time.Local); err == nil && t.Format(queueMinute) == raw {
		return raw, nil
	}
	return "", errors.New("定时执行时间无效，请精确到分钟")
}

func validateProductionSchedule(order *model.CoreSqlOrder, actor, after string, now time.Time) error {
	if systemActor(actor) || order.Delay != "manual" || !productionEvidence(order, actor, now.Unix()) {
		return errors.New("生产审批无效或执行人不符合要求")
	}
	if after != "" {
		at, err := time.ParseInLocation(queueMinute, after, time.Local)
		if err != nil || at.Format(queueMinute) != after || !at.After(now) || at.Unix() >= order.ApprovedUntil {
			return errors.New("定时执行时间须晚于当前时间且早于审批到期时间")
		}
	}
	return nil
}

func validateQueueRequest(order *model.CoreSqlOrder, actor, after string) error {
	if order == nil || order.WorkId == "" || actor == "" {
		return errors.New("无效执行请求")
	}
	if order.ProductionApprover != "" {
		if err := validateProductionSchedule(order, actor, after, time.Now()); err != nil {
			return err
		}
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
	if after != "" && order.ProductionApprover == "" {
		if _, err := time.ParseInLocation(queueMinute, after, time.Local); err != nil {
			return errors.New("定时执行时间无效")
		}
	}
	return nil
}

// QueueAutomaticOrder participates in the submission transaction, so a crash
// cannot commit an automatic order while losing its execution intent.
func QueueAutomaticOrder(db *gorm.DB, order *model.CoreSqlOrder, limit uint32) error {
	return db.Transaction(func(tx *gorm.DB) error {
		return orders.EnqueueTx(tx, order, "AutoTask Robot", limit, "", model.OrderStatusAuditing)
	})
}

func validateQueuedAutoTask(order *model.CoreSqlOrder) error {
	task, err := MatchAutoTask(workOrderDB(), order)
	if err != nil {
		return errors.New("自动任务配置复核失败")
	}
	if task == nil {
		return errors.New("自动任务已停用或不再匹配当前 SQL 类型和目标库表")
	}
	if task.Affectrow > 0 && (order.QueueLimit == 0 || uint32(task.Affectrow) < order.QueueLimit) {
		order.QueueLimit = uint32(task.Affectrow)
	}
	return nil
}
