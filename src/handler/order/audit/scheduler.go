package audit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"engine/governance"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"Yearning-go/src/model"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var taskCancels sync.Map
var queueConfig = governance.Defaults()

func orderFingerprint(o *model.CoreSqlOrder) string {
	b := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%s\x00%d\x00%d\x00%s\x00%d", o.SQL, o.SourceId, o.DataBase, o.SQLRevision, o.Type, o.DDLMethod, o.TxMode)))
	return hex.EncodeToString(b[:])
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
	return workOrderDB().Transaction(func(tx *gorm.DB) error { return queueOrderTx(tx, order, actor, limit, after, from...) })
}

// QueueAutomaticOrder participates in the submission transaction, so a crash
// cannot commit an automatic order while losing its execution intent.
func QueueAutomaticOrder(db *gorm.DB, order *model.CoreSqlOrder, limit uint32) error {
	return db.Transaction(func(tx *gorm.DB) error {
		return queueOrderTx(tx, order, "AutoTask Robot", limit, "", model.OrderStatusAuditing)
	})
}

func queueOrderTx(tx *gorm.DB, order *model.CoreSqlOrder, actor string, limit uint32, after string, from ...int) error {
	// One existing singleton row serializes bounded queue admission across callers.
	var settings model.CoreGlobalConfiguration
	if err := tx.Select("id").Clauses(clause.Locking{Strength: "UPDATE"}).First(&settings).Error; err != nil {
		return err
	}
	var current model.CoreSqlOrder
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("work_id = ?", order.WorkId).First(&current).Error; err != nil {
		return err
	}
	if current.QueueState == "queued" || current.QueueState == "claimed" || current.QueueState == "running" || current.QueueState == "cancelling" || current.QueueState == "unknown" {
		return errors.New("该工单已有持久执行请求，请查看等待原因或核对未知结果")
	}
	allowed := false
	for _, status := range from {
		allowed = allowed || current.Status == uint(status)
	}
	if !allowed || current.CurrentStep != order.CurrentStep || orderFingerprint(&current) != orderFingerprint(order) {
		return errors.New("工单内容或状态已变化")
	}
	var records []model.CoreSqlRecord
	if err := tx.Where("work_id = ?", current.WorkId).Find(&records).Error; err != nil {
		return err
	}
	if len(records) > 0 {
		if err := checkExecutionRecords(records); err != nil {
			return err
		}
	}
	var pending []model.CoreSqlOrder
	if err := tx.Select("id,username,source_id").Clauses(clause.Locking{Strength: "UPDATE"}).Where("queue_state IN ?", []string{"queued", "claimed", "running", "cancelling"}).Limit(queueConfig.Queue + 1).Find(&pending).Error; err != nil {
		return err
	}
	user, source := 0, 0
	for _, o := range pending {
		if o.Username == current.Username {
			user++
		}
		if o.SourceId == current.SourceId {
			source++
		}
	}
	if len(pending) >= queueConfig.Queue || user >= queueConfig.QueuePerUser || source >= queueConfig.PerSource {
		return governance.ErrBusy
	}
	reason := "等待执行名额"
	if after != "" {
		reason = "等待定时执行：" + after
	}
	result := tx.Model(&current).Updates(map[string]any{"status": model.OrderStatusWaiting, "queue_state": "queued", "queue_reason": reason, "queue_actor": actor, "queue_owner": "", "queue_hash": orderFingerprint(&current), "queue_after": after, "queue_at": time.Now().UnixMilli(), "queue_limit": limit, "queue_step": order.QueueStep})
	if result.Error != nil {
		return result.Error
	}
	return tx.Create(&model.CoreWorkflowDetail{WorkId: current.WorkId, Username: actor, Time: time.Now().Format("2006-01-02 15:04"), Action: "已提交持久执行队列；" + reason}).Error
}

// RecoverExecutionQueue runs only after acquiring the platform instance lock.
// A claimed but undispatched waiting order can resume; sent writes never replay.
func RecoverExecutionQueue() error {
	var orders []model.CoreSqlOrder
	if err := workOrderDB().Where("queue_state IN ?", []string{"claimed", "running", "cancelling"}).Find(&orders).Error; err != nil {
		return err
	}
	for _, order := range orders {
		if err := recoverExecutionOrder(&order); err != nil {
			return err
		}
	}
	return nil
}

func recoverExecutionOrder(order *model.CoreSqlOrder) error {
	state, reason := "unknown", "执行工作进程退出，结果待核对，禁止自动重放"
	if order.Status == model.OrderStatusWaiting && order.QueueState == "claimed" {
		state, reason = "queued", "恢复尚未派发的任务，等待执行名额"
	}
	if order.Status == model.OrderStatusFinished {
		state, reason = "done", "执行完成"
	}
	if order.Status == model.OrderStatusFailed {
		var unknown int64
		if err := workOrderDB().Model(&model.CoreSqlRecord{}).Where("work_id = ? AND (execution_state = 'unknown' OR attempt_state = 'unknown')", order.WorkId).Count(&unknown).Error; err != nil {
			return err
		}
		if unknown == 0 {
			state, reason = "done", "执行已结束"
		}
	}
	return workOrderDB().Model(&model.CoreSqlOrder{}).Where("id = ? AND queue_owner = ? AND queue_state = ?", order.ID, order.QueueOwner, order.QueueState).Updates(map[string]any{"queue_state": state, "queue_reason": reason, "queue_owner": ""}).Error
}

// Keep the worker slot until recovery is persisted; only this worker owns the claim.
func recoverExitedWorker(ctx context.Context, id uint, owner string) {
	for {
		var order model.CoreSqlOrder
		err := workOrderDB().Where("id = ? AND queue_owner = ? AND queue_state IN ?", id, owner, []string{"claimed", "running"}).First(&order).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return
		}
		if err == nil {
			err = recoverExecutionOrder(&order)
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

func RunExecutionQueue(ctx context.Context) {
	sem := make(chan struct{}, queueConfig.Changes)
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		var orders []model.CoreSqlOrder
		if err := workOrderDB().Select("id, work_id, source_id, username").Where("queue_state = 'queued' AND status = ? AND (queue_after = '' OR queue_after <= ?)", model.OrderStatusWaiting, time.Now().Format("2006-01-02 15:04")).Order("queue_at, id").Limit(queueConfig.Queue).Find(&orders).Error; err != nil {
			slog.Error("execution_queue_scan_failed")
		}
		users, sources := map[string]bool{}, map[string]bool{}
		for _, order := range orders {
			if users[order.Username] || sources[order.SourceId] {
				continue
			}
			select {
			case sem <- struct{}{}:
				users[order.Username], sources[order.SourceId] = true, true
				go func(id uint) { defer func() { <-sem }(); runQueuedOrder(ctx, id) }(order.ID)
			default:
			}
		}
		select {
		case <-ctx.Done():
			taskCancels.Range(func(_, v any) bool { v.(context.CancelFunc)(); return true })
			return
		case <-ticker.C:
		}
	}
}

func runQueuedOrder(ctx context.Context, id uint) {
	owner := uuid.NewString()
	needsRecovery, async := false, false
	defer func(parent context.Context) {
		if needsRecovery && !async {
			recoverExitedWorker(parent, id, owner)
		}
	}(ctx)
	defer func() {
		if recover() != nil {
			slog.Error("execution_queue_worker_panicked", "order_id", id)
			_ = workOrderDB().Model(&model.CoreSqlOrder{}).Where("id = ? AND queue_owner = ?", id, owner).Updates(map[string]any{"queue_state": "unknown", "queue_reason": "执行工作进程异常，结果待核对，禁止重放"}).Error
		}
	}()
	claim := workOrderDB().Model(&model.CoreSqlOrder{}).Where("id = ? AND queue_state = 'queued' AND status = ?", id, model.OrderStatusWaiting).Updates(map[string]any{"queue_state": "claimed", "queue_owner": owner, "queue_reason": "正在申请执行名额"})
	if claim.Error != nil {
		// A lost commit response can still leave our claim in the database.
		needsRecovery = true
		return
	}
	if claim.RowsAffected != 1 {
		return
	}
	needsRecovery = true
	var order model.CoreSqlOrder
	if err := workOrderDB().Where("id = ? AND queue_owner = ? AND queue_state = 'claimed'", id, owner).First(&order).Error; err != nil {
		return
	}
	if order.BatchId != "" {
		var predecessors int64
		err := workOrderDB().Model(&model.CoreSqlOrder{}).Where("batch_id = ? AND id < ? AND status <> ?", order.BatchId, order.ID, model.OrderStatusFinished).Count(&predecessors).Error
		if err != nil || predecessors > 0 {
			needsRecovery = workOrderDB().Model(&model.CoreSqlOrder{}).Where("id = ? AND queue_owner = ? AND queue_state = 'claimed'", id, owner).Updates(map[string]any{"queue_state": "queued", "queue_reason": "等待批次前序工单完成", "queue_owner": ""}).Error != nil
			return
		}
	}
	ctx, cancel := context.WithCancel(ctx)
	taskCancels.Store(order.WorkId, cancel)
	defer func() { cancel(); taskCancels.Delete(order.WorkId) }()
	var err error
	if order.QueueHash != orderFingerprint(&order) {
		err = errors.New("排队后工单内容已变化，禁止执行")
	}
	if err == nil && order.QueueActor == "AutoTask Robot" {
		err = validateQueuedAutoTask(&order)
	}
	if err == nil {
		async, err = executeAdmittedOrder(ctx, &order, order.QueueActor, order.QueueLimit, model.OrderStatusWaiting)
	}
	if async {
		return
	} // OSC reconciliation finalizes the persisted queue as well.
	var current model.CoreSqlOrder
	if readErr := workOrderDB().Where("id = ?", id).First(&current).Error; readErr != nil {
		return
	}
	state, reason := "done", "执行已结束"
	if errors.Is(err, governance.ErrBusy) && current.Status == model.OrderStatusWaiting {
		state, reason = "queued", "资源繁忙，等待执行名额"
	} else if current.Status == model.OrderStatusWaiting {
		state, reason = "blocked", "执行前检查未通过"
		if err != nil {
			reason += "：" + err.Error()
		}
	} else if current.Status == model.OrderStatusExecuting {
		state, reason = "unknown", "执行收尾尚未落库，结果待核对，禁止自动重放"
	} else {
		var unknown int64
		if readErr := workOrderDB().Model(&model.CoreSqlRecord{}).Where("work_id = ? AND (execution_state = 'unknown' OR attempt_state = 'unknown')", order.WorkId).Count(&unknown).Error; readErr != nil {
			return
		}
		if unknown > 0 {
			state, reason = "unknown", "执行结果未知，请核对目标状态及审计，禁止自动重放"
		}
	}
	if len([]rune(reason)) > 250 {
		reason = string([]rune(reason)[:250])
	}
	needsRecovery = workOrderDB().Model(&model.CoreSqlOrder{}).Where("id = ? AND queue_owner = ? AND queue_state IN ?", id, owner, []string{"claimed", "running"}).Updates(map[string]any{"queue_state": state, "queue_reason": reason, "queue_owner": ""}).Error != nil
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

func cancelQueuedOrder(workID, actor string) (bool, error) {
	var changed bool
	err := workOrderDB().Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&model.CoreSqlOrder{}).Where("work_id = ? AND status = ? AND queue_state IN ?", workID, model.OrderStatusWaiting, []string{"queued", "claimed", "blocked"}).Updates(map[string]any{"queue_state": "cancelled", "queue_reason": "执行请求已取消，未派发", "status": model.OrderStatusFailed})
		if result.Error != nil {
			return result.Error
		}
		changed = result.RowsAffected == 1
		if !changed {
			return nil
		}
		return tx.Create(&model.CoreWorkflowDetail{WorkId: workID, Username: actor, Time: time.Now().Format("2006-01-02 15:04"), Action: "已取消持久排队任务，未派发"}).Error
	})
	if changed && err == nil {
		if cancel, ok := taskCancels.Load(workID); ok {
			cancel.(context.CancelFunc)()
		}
	}
	return changed, err
}

func cancelRunningOrder(workID, actor string) (bool, error) {
	cancel, ok := taskCancels.Load(workID)
	if !ok {
		return false, nil
	}
	changed := false
	err := workOrderDB().Transaction(func(tx *gorm.DB) error {
		r := tx.Model(&model.CoreSqlOrder{}).Where("work_id = ? AND status = ? AND queue_state = 'running' AND ddl_method <> ?", workID, model.OrderStatusExecuting, model.DDLMethodGhost).Update("queue_reason", "取消请求已提交，等待实际执行结果")
		if r.Error != nil {
			return r.Error
		}
		changed = r.RowsAffected == 1
		if !changed {
			return nil
		}
		return tx.Create(&model.CoreWorkflowDetail{WorkId: workID, Username: actor, Time: time.Now().Format("2006-01-02 15:04"), Action: "已请求取消执行；未确认前保留 unknown，禁止重放"}).Error
	})
	if changed && err == nil {
		cancel.(context.CancelFunc)()
	}
	return changed, err
}
