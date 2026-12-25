package scheduler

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

	"Yearning-go/src/engine"
	"Yearning-go/src/model"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Queue owns the durable claims, cancellation handles and admission budget.
type Queue struct {
	db        func() *gorm.DB
	config    governance.Config
	admission *governance.Governor
	capacity  sync.Map
	cancels   sync.Map
}

func New(db func() *gorm.DB, config governance.Config) *Queue {
	return &Queue{db: db, config: config, admission: governance.New(config)}
}

// Dispatch returns true when an asynchronous job takes over finalization.
type Dispatch func(context.Context, *model.CoreSqlOrder) (bool, error)

func CheckExecutionRecords(records []model.CoreSqlRecord) error {
	states := make([]string, 0, len(records)*2)
	for _, r := range records {
		states = append(states, r.ExecutionState)
		if r.AttemptState != "" {
			states = append(states, r.AttemptState)
		}
	}
	return engine.CheckExecutionRetry(states)
}

func Fingerprint(o *model.CoreSqlOrder) string {
	b := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%s\x00%d\x00%d\x00%s\x00%d", o.SQL, o.SourceId, o.DataBase, o.SQLRevision, o.Type, o.DDLMethod, o.TxMode)))
	return hex.EncodeToString(b[:])
}

func (q *Queue) EnqueueTx(tx *gorm.DB, order *model.CoreSqlOrder, actor string, limit uint32, after string, from ...int) error {
	return q.enqueue(tx, order, actor, limit, after, "queued", from...)
}

// SequenceTx records explicitly requested successors outside runnable queue limits.
func (q *Queue) SequenceTx(tx *gorm.DB, order *model.CoreSqlOrder, actor, after string) error {
	return q.enqueue(tx, order, actor, 0, after, "sequenced", model.OrderStatusWaiting)
}

func (q *Queue) enqueue(tx *gorm.DB, order *model.CoreSqlOrder, actor string, limit uint32, after, state string, from ...int) error {
	// One existing singleton row serializes bounded queue admission across callers.
	var settings model.CoreGlobalConfiguration
	if err := tx.Select("id").Clauses(clause.Locking{Strength: "UPDATE"}).First(&settings).Error; err != nil {
		return err
	}
	var current model.CoreSqlOrder
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("work_id = ?", order.WorkId).First(&current).Error; err != nil {
		return err
	}
	if state == "promote" {
		if current.BatchId == "" || current.QueueState != "sequenced" || current.QueueActor != actor || actor == "" || current.QueueHash != Fingerprint(&current) {
			return errors.New("批次执行请求已变化")
		}
		state = "queued"
	} else if current.QueueState == "sequenced" {
		return errors.New("该工单已在等待前序工单完成")
	}
	if current.QueueState == "queued" || current.QueueState == "claimed" || current.QueueState == "running" || current.QueueState == "cancelling" || current.QueueState == "unknown" {
		return errors.New("该工单已有持久执行请求，请查看等待原因或核对未知结果")
	}
	allowed := false
	for _, status := range from {
		allowed = allowed || current.Status == uint(status)
	}
	if !allowed || current.BatchId != order.BatchId || current.CurrentStep != order.CurrentStep || Fingerprint(&current) != Fingerprint(order) {
		return errors.New("工单内容或状态已变化")
	}
	// Individual execution must not reserve a slot ahead of a dependency.
	if state == "queued" && current.BatchId != "" {
		var unfinished int64
		if err := tx.Model(&model.CoreSqlOrder{}).Where("batch_id=? AND id<? AND status<>?", current.BatchId, current.ID, model.OrderStatusFinished).Count(&unfinished).Error; err != nil {
			return err
		}
		if unfinished > 0 {
			return errors.New("前序工单尚未成功，请按项目顺序执行")
		}
	}
	var records []model.CoreSqlRecord
	if err := tx.Where("work_id = ?", current.WorkId).Find(&records).Error; err != nil {
		return err
	}
	if len(records) > 0 {
		if err := CheckExecutionRecords(records); err != nil {
			return err
		}
	}
	reason := "等待执行名额"
	if state == "sequenced" {
		if current.BatchId == "" || actor == "" {
			return errors.New("无效批次执行请求")
		}
		reason = "等待批次前序工单完成"
	} else {
		var pending []model.CoreSqlOrder
		if err := tx.Select("id,username,source_id").Clauses(clause.Locking{Strength: "UPDATE"}).Where("queue_state IN ?", []string{"queued", "claimed", "running", "cancelling"}).Limit(q.config.Queue + 1).Find(&pending).Error; err != nil {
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
		if len(pending) >= q.config.Queue || user >= q.config.QueuePerUser || source >= q.config.PerSource {
			return governance.ErrBusy
		}
	}
	if after != "" && state != "sequenced" {
		reason = "等待定时执行：" + after
	}
	result := tx.Model(&current).Updates(map[string]any{"status": model.OrderStatusWaiting, "queue_state": state, "queue_reason": reason, "queue_actor": actor, "queue_owner": "", "queue_hash": Fingerprint(&current), "queue_after": after, "queue_at": time.Now().UnixMilli(), "queue_limit": limit, "queue_step": order.QueueStep})
	if result.Error != nil {
		return result.Error
	}
	return tx.Create(&model.CoreWorkflowDetail{WorkId: current.WorkId, Username: actor, Time: time.Now().Format("2006-01-02 15:04"), Action: "已提交持久执行队列；" + reason}).Error
}

// Finalize commits the terminal order status and its queue outcome together.
// Do not use the canceled worker context for this last evidence write.
func (q *Queue) Finalize(workID string, execErr error) error {
	status := model.OrderStatusFinished
	if execErr != nil {
		status = model.OrderStatusFailed
	}
	return q.db().Transaction(func(tx *gorm.DB) error {
		state, reason := "done", "执行已结束"
		var unknown int64
		if err := tx.Model(&model.CoreSqlRecord{}).Where("work_id = ? AND (execution_state = 'unknown' OR attempt_state = 'unknown')", workID).Count(&unknown).Error; err != nil {
			return err
		}
		if unknown > 0 {
			state, reason = "unknown", "执行结果待核对，禁止自动重放"
			status = model.OrderStatusFailed
		}
		result := tx.Model(&model.CoreSqlOrder{}).Where("work_id =? AND `status` =?", workID, model.OrderStatusExecuting).Update("status", status)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return nil
		}
		if err := tx.Model(&model.CoreSqlOrder{}).Where("work_id = ? AND queue_state IN ?", workID, []string{"running", "claimed", "cancelling"}).Updates(map[string]any{"queue_state": state, "queue_reason": reason, "queue_owner": ""}).Error; err != nil {
			return err
		}
		if status == model.OrderStatusFinished {
			return tx.Model(&model.CoreSqlOrder{}).Where("work_id = ? AND queue_actor = 'AutoTask Robot' AND queue_step > 0", workID).Update("current_step", gorm.Expr("queue_step")).Error
		}
		return nil
	})
}

// RunOne and the final execution claim independently check predecessors.
func (q *Queue) PromoteReady(ctx context.Context) error {
	db := q.db().WithContext(ctx)
	var ready []model.CoreSqlOrder
	if err := db.Where("queue_state = 'sequenced' AND status = ? AND batch_id <> ''", model.OrderStatusWaiting).
		Where("NOT EXISTS (SELECT 1 FROM core_sql_orders p WHERE p.batch_id=core_sql_orders.batch_id AND p.id<core_sql_orders.id AND p.status<>?)", model.OrderStatusFinished).
		Order("queue_at,id").Limit(q.config.Queue).Find(&ready).Error; err != nil {
		return err
	}
	for i := range ready {
		o := &ready[i]
		if o.QueueState != "sequenced" || o.BatchId == "" {
			continue
		}
		if o.QueueHash != Fingerprint(o) || o.QueueActor == "" {
			if err := db.Model(o).Where("queue_state='sequenced' AND queue_hash=?", o.QueueHash).Updates(map[string]any{"queue_state": "blocked", "queue_reason": "排队后执行请求已变化，禁止执行"}).Error; err != nil {
				return err
			}
			continue
		}
		err := db.Transaction(func(tx *gorm.DB) error {
			return q.enqueue(tx, o, o.QueueActor, 0, o.QueueAfter, "promote", model.OrderStatusWaiting)
		})
		if err != nil && !errors.Is(err, governance.ErrBusy) {
			return err
		}
	}
	return nil
}

func (q *Queue) Run(ctx context.Context, dispatch Dispatch) {
	var workers sync.WaitGroup
	defer workers.Wait()
	sem := make(chan struct{}, q.config.Changes)
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for ctx.Err() == nil {
		if err := q.PromoteReady(ctx); err != nil && ctx.Err() == nil {
			slog.Error("batch_queue_promotion_failed")
		}
		var orders []model.CoreSqlOrder
		if err := q.db().WithContext(ctx).Select("id, work_id, source_id, username").Where("queue_state = 'queued' AND status = ? AND (queue_after = '' OR queue_after <= ?)", model.OrderStatusWaiting, time.Now().Format("2006-01-02 15:04")).Order("queue_at, id").Limit(q.config.Queue).Find(&orders).Error; err != nil {
			if ctx.Err() != nil {
				return
			}
			slog.Error("execution_queue_scan_failed")
			orders = nil
		}
		users, sources := map[string]bool{}, map[string]bool{}
		for _, order := range orders {
			if ctx.Err() != nil {
				return
			}
			if users[order.Username] || sources[order.SourceId] {
				continue
			}
			select {
			case sem <- struct{}{}:
				users[order.Username], sources[order.SourceId] = true, true
				workers.Go(func() { defer func() { <-sem }(); q.RunOne(ctx, order.ID, dispatch) })
			default:
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (q *Queue) RunOne(ctx context.Context, id uint, dispatch Dispatch) {
	if ctx.Err() != nil {
		return
	}
	owner := uuid.NewString()
	needsRecovery, async := false, false
	defer func(parent context.Context) {
		if needsRecovery && !async && parent.Err() == nil {
			q.recoverExitedWorker(parent, id, owner)
		}
	}(ctx)
	defer func() {
		if recover() != nil {
			slog.Error("execution_queue_worker_panicked", "order_id", id)
			_ = q.db().Model(&model.CoreSqlOrder{}).Where("id = ? AND queue_owner = ?", id, owner).Updates(map[string]any{"queue_state": "unknown", "queue_reason": "执行工作进程异常，结果待核对，禁止重放"}).Error
		}
	}()
	claim := q.db().WithContext(ctx).Model(&model.CoreSqlOrder{}).Where("id = ? AND queue_state = 'queued' AND status = ? AND (queue_after = '' OR queue_after <= ?)", id, model.OrderStatusWaiting, time.Now().Format("2006-01-02 15:04")).Updates(map[string]any{"queue_state": "claimed", "queue_owner": owner, "queue_reason": "正在申请执行名额"})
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
	if err := q.db().WithContext(ctx).Where("id = ? AND queue_owner = ? AND queue_state = 'claimed'", id, owner).First(&order).Error; err != nil {
		return
	}
	if order.BatchId != "" {
		var predecessors int64
		err := q.db().WithContext(ctx).Model(&model.CoreSqlOrder{}).Where("batch_id = ? AND id < ? AND status <> ?", order.BatchId, order.ID, model.OrderStatusFinished).Count(&predecessors).Error
		if err != nil || predecessors > 0 {
			if ctx.Err() != nil {
				return
			}
			needsRecovery = q.db().Model(&model.CoreSqlOrder{}).Where("id = ? AND queue_owner = ? AND queue_state = 'claimed'", id, owner).Updates(map[string]any{"queue_state": "queued", "queue_reason": "等待批次前序工单完成", "queue_owner": ""}).Error != nil
			return
		}
	}
	ctx, cancel := context.WithCancel(ctx)
	q.cancels.Store(order.WorkId, cancel)
	defer func() { cancel(); q.cancels.Delete(order.WorkId) }()
	var err error
	if order.QueueHash != Fingerprint(&order) {
		err = errors.New("排队后工单内容已变化，禁止执行")
	}
	if ctx.Err() != nil {
		return
	}
	if err == nil {
		async, err = dispatch(ctx, &order)
	}
	if async {
		return
	} // OSC reconciliation finalizes the persisted queue as well.
	var current model.CoreSqlOrder
	if readErr := q.db().Where("id = ?", id).First(&current).Error; readErr != nil {
		return
	}
	state, reason := "done", "执行已结束"
	if ctx.Err() != nil && current.Status == model.OrderStatusWaiting {
		// Preserve the claim for the next owner to reconcile against the evidence.
		return
	}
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
		if readErr := q.db().Model(&model.CoreSqlRecord{}).Where("work_id = ? AND (execution_state = 'unknown' OR attempt_state = 'unknown')", order.WorkId).Count(&unknown).Error; readErr != nil {
			return
		}
		if unknown > 0 {
			state, reason = "unknown", "执行结果未知，请核对目标状态及审计，禁止自动重放"
		}
	}
	if len([]rune(reason)) > 250 {
		reason = string([]rune(reason)[:250])
	}
	needsRecovery = q.db().Model(&model.CoreSqlOrder{}).Where("id = ? AND queue_owner = ? AND queue_state IN ?", id, owner, []string{"claimed", "running"}).Updates(map[string]any{"queue_state": state, "queue_reason": reason, "queue_owner": ""}).Error != nil
}

func (q *Queue) CancelQueued(workID, actor string) (bool, error) {
	var changed bool
	err := q.db().Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&model.CoreSqlOrder{}).Where("work_id = ? AND status = ? AND queue_state IN ?", workID, model.OrderStatusWaiting, []string{"queued", "sequenced", "claimed", "blocked"}).Updates(map[string]any{"queue_state": "cancelled", "queue_reason": "执行请求已取消，未派发", "status": model.OrderStatusFailed})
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
		if cancel, ok := q.cancels.Load(workID); ok {
			cancel.(context.CancelFunc)()
		}
	}
	return changed, err
}

func (q *Queue) CancelRunning(workID, actor string) (bool, error) {
	cancel, ok := q.cancels.Load(workID)
	if !ok {
		return false, nil
	}
	changed := false
	err := q.db().Transaction(func(tx *gorm.DB) error {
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
