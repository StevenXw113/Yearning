package scheduler

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"Yearning-go/src/model"
	"gorm.io/gorm"
)

// Recover runs only after acquiring the platform instance lock.
// A claimed but undispatched waiting order can resume; sent writes never replay.
func (q *Queue) Recover(ctx context.Context) error {
	var orders []model.CoreSqlOrder
	if err := q.db().WithContext(ctx).Where("queue_state IN ?", []string{"claimed", "running", "cancelling"}).Find(&orders).Error; err != nil {
		return err
	}
	for _, order := range orders {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := q.recoverOrder(ctx, &order); err != nil {
			return err
		}
	}
	return nil
}

func (q *Queue) recoverOrder(ctx context.Context, order *model.CoreSqlOrder) error {
	var records []model.CoreSqlRecord
	if err := q.db().WithContext(ctx).Select("execution_state", "attempt_state").Where("work_id = ?", order.WorkId).Find(&records).Error; err != nil {
		return err
	}
	state, reason := recoveryState(order.Status, order.QueueState, records)
	return q.db().WithContext(ctx).Model(&model.CoreSqlOrder{}).Where("id = ? AND queue_owner = ? AND queue_state = ? AND status = ?", order.ID, order.QueueOwner, order.QueueState, order.Status).Updates(map[string]any{"queue_state": state, "queue_reason": reason, "queue_owner": ""}).Error
}

// Evidence overrides a stale status. Only a claim that demonstrably never
// reached dispatch may return to the queue after a crash or leader handoff.
func recoveryState(status uint, queueState string, records []model.CoreSqlRecord) (string, string) {
	for _, r := range records {
		if r.ExecutionState == "unknown" || r.AttemptState == "unknown" {
			return "unknown", "执行结果未知，请核对目标状态及审计，禁止自动重放"
		}
	}
	switch status {
	case model.OrderStatusWaiting:
		if queueState == "claimed" && (len(records) == 0 || CheckExecutionRecords(records) == nil) {
			return "queued", "恢复尚未派发的任务，等待执行名额"
		}
	case model.OrderStatusFinished:
		return "done", "执行完成"
	case model.OrderStatusFailed:
		return "done", "执行已结束"
	}
	return "unknown", "执行工作进程退出，结果待核对，禁止自动重放"
}

// Keep the worker slot until recovery is persisted; only this worker owns the claim.
func (q *Queue) recoverExitedWorker(ctx context.Context, id uint, owner string) {
	for {
		var order model.CoreSqlOrder
		err := q.db().WithContext(ctx).Where("id = ? AND queue_owner = ? AND queue_state IN ?", id, owner, []string{"claimed", "running"}).First(&order).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return
		}
		if err == nil {
			err = q.recoverOrder(ctx, &order)
		}
		if err == nil {
			return
		}
		slog.Error("execution_queue_recovery_failed", "order_id", id)
		select {
		case <-ctx.Done():
			return
		case <-time.After(500 * time.Millisecond):
		}
	}
}
