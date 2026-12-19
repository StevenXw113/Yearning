package audit

import (
	"Yearning-go/src/engine"
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/calls"
	"Yearning-go/src/model"
	"context"
	"encoding/hex"
	"encoding/json"
	"engine/api"
	"errors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"time"
)

type oscClient interface {
	OSC(context.Context, *api.OSCRequest) (*api.OSCReply, error)
}
type remoteOSCJob struct {
	client  oscClient
	request *api.OSCRequest
}

func (j *remoteOSCJob) call(operation string) (*api.OSCReply, error) {
	ctx, cancel := context.WithTimeout(orders.ctx, 40*time.Second)
	defer cancel()
	req := *j.request
	req.Operation = operation
	if operation == "status" || operation == "cancel" {
		req.Execution = nil
		req.Options = ""
	}
	rep, err := j.client.OSC(ctx, &req)
	if err != nil {
		return rep, err
	}
	if rep == nil || !rep.Ok {
		return rep, calls.CombineReplyErr(rep, nil)
	}
	return rep, nil
}
func (j *remoteOSCJob) abort() bool {
	rep, err := j.call("cancel")
	return err == nil && rep != nil && rep.Ok
}
func newRemoteOSCJob(order *model.CoreSqlOrder, source *model.CoreDataSource, rule *engine.AuditRole, actor string) (*remoteOSCJob, error) {
	client, err := calls.Client()
	if err != nil {
		return nil, err
	}
	wire, err := calls.DataSourceToAPI(source)
	if err != nil {
		return nil, err
	}
	req := &api.OSCRequest{Version: api.DataSourceContractVersion, JobID: order.WorkId, Revision: order.SQLRevision, Actor: actor, Options: model.C.General.GhOstArgs, Execution: &api.ExecRequest{Order: calls.OrderToAPI(order), Source: wire, RuleSet: engine.AuditRoleToAPI(rule)}}
	if order.RequiresDBAApproval {
		req.Execution.DBAApproval = &api.DBAApproval{Approved: true, Approver: order.DBAApprover, Reason: order.DBAApprovalReason}
	}
	job := &remoteOSCJob{client: client, request: req}
	if _, err = job.call("validate"); err != nil {
		return nil, err
	}
	return job, nil
}

// Commit unknown evidence before asking the engine to start. Transport loss never
// authorizes another start; numeric progress and final evidence remain host-owned.
func runRemoteOSC(order *model.CoreSqlOrder, actor string, job *remoteOSCJob) error {
	defer orders.running.Delete(order.WorkId)
	_, err := prepareExecution(workOrderDB(), order, 0, nil)
	if err != nil {
		return errors.New("OSC 执行保护校验失败，禁止重复执行")
	}
	if err = oscUpdate(order.WorkId, "OSC(gh-ost，引擎执行) 已派发"); err != nil {
		return err
	}
	if orders.ctx.Err() != nil {
		return context.Canceled
	}
	rep, err := job.call("start")
	if err != nil {
		if orders.ctx.Err() != nil {
			return context.Canceled
		}
		rep, err = job.call("status")
		if orders.ctx.Err() != nil {
			return context.Canceled
		}
		if err != nil {
			return errors.New("OSC 派发结果未知，等待持久日志对账，禁止重新派发")
		}
	}
	// Once started, progress loss is tolerated briefly; exceeding this window asks
	// the engine to cancel and leaves the persisted outcome unknown.
	failures := 0
	last := ""
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for rep.State == "running" {
		select {
		case <-orders.ctx.Done():
			return context.Canceled
		case <-ticker.C:
		}
		if orders.ctx.Err() != nil {
			return context.Canceled
		}
		rep, err = job.call("status")
		if orders.ctx.Err() != nil {
			return context.Canceled
		}
		if err != nil {
			failures++
			if failures >= 3 {
				job.abort()
				return errors.New("OSC 状态无法确认，请人工核对，禁止重试")
			}
			rep = &api.OSCReply{State: "running"}
			continue
		}
		failures = 0
		if rep.Progress != "" && rep.Progress != last {
			if err = oscUpdate(order.WorkId, rep.Progress); err != nil {
				job.abort()
				return err
			}
			last = rep.Progress
		}
	}
	if rep.State != "succeeded" {
		return errors.New("OSC 执行失败或结果未知，请人工核对，禁止自动重试")
	}
	return persistOSCConfirmation(order, actor, rep)
}

// The order lock makes normal completion and startup reconciliation idempotent.
// A rollback leaves the original unknown marker and permits reconciliation only.
func persistOSCConfirmation(order *model.CoreSqlOrder, actor string, rep *api.OSCReply) error {
	if rep == nil || !rep.Ok || rep.JobID != order.WorkId || rep.State != "succeeded" || rep.Evidence == "" {
		return errors.New("OSC 缺少已确认切表证据，保持 unknown")
	}
	if rep.OrderDigest != api.OSCOrderDigest(order.WorkId, order.SourceId, order.DataBase, order.SQL, order.SQLRevision) {
		return errors.New("OSC 回执与工单版本不匹配，保持 unknown")
	}
	var evidence struct {
		Committed  bool     `json:"committed"`
		TargetHash string   `json:"target_hash"`
		OldHash    string   `json:"old_hash"`
		Artifacts  []string `json:"artifacts"`
	}
	if json.Unmarshal([]byte(rep.Evidence), &evidence) != nil || !evidence.Committed || !validOSCHash(evidence.TargetHash) || !validOSCHash(evidence.OldHash) || rep.Owner == "" || rep.Epoch < 1 {
		return errors.New("OSC 切表证据无效，保持 unknown")
	}
	proof, err := json.Marshal(map[string]any{"job_id": rep.JobID, "owner": rep.Owner, "epoch": rep.Epoch, "order_digest": rep.OrderDigest, "evidence": evidence})
	if err != nil {
		return err
	}
	if rep.Actor != "" {
		actor = rep.Actor
	}
	err = workOrderDB().Transaction(func(tx *gorm.DB) error {
		var current model.CoreSqlOrder
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("work_id =?", order.WorkId).First(&current).Error; err != nil {
			return err
		}
		if current.DDLMethod != model.DDLMethodGhost || current.SQLRevision != order.SQLRevision || current.SQL != order.SQL {
			return errors.New("OSC 工单与执行证据不匹配")
		}
		var records []model.CoreSqlRecord
		if err := tx.Where("work_id =?", order.WorkId).Find(&records).Error; err != nil {
			return err
		}
		if len(records) != 1 || records[0].SQLRevision != current.SQLRevision || records[0].SQL != current.SQL {
			return errors.New("OSC 执行记录不匹配")
		}
		marker := records[0]
		if marker.ExecutionState == "succeeded" && marker.AttemptState == "succeeded" && current.Status == model.OrderStatusFinished {
			return nil
		}
		if marker.ExecutionState != "unknown" || marker.AttemptState != "unknown" || (current.Status != model.OrderStatusExecuting && current.Status != model.OrderStatusFailed) {
			return errors.New("OSC 状态无法安全对账")
		}
		result := tx.Model(&marker).Updates(map[string]any{"state": "已执行", "execution_state": "succeeded", "attempt_state": "succeeded", "osc_receipt": model.JSON(proof)})
		if result.Error != nil || result.RowsAffected != 1 {
			return errors.New("record persistence failed")
		}
		result = tx.Create(&model.CoreWorkflowDetail{WorkId: order.WorkId, Username: actor, Time: time.Now().Format("2006-01-02 15:04"), Action: i18n.DefaultLang.Load(i18n.ORDER_EXECUTE_STATE)})
		if result.Error != nil || result.RowsAffected != 1 {
			return errors.New("workflow persistence failed")
		}
		result = tx.Model(&model.CoreSqlOrder{}).Where("work_id =? AND status IN ?", order.WorkId, []int{model.OrderStatusExecuting, model.OrderStatusFailed}).Updates(map[string]any{"status": model.OrderStatusFinished, "osc_info": "OSC 切表回执、目标及临时表已对账", "queue_state": "done", "queue_reason": "OSC 已对账完成", "queue_owner": ""})
		if result.Error != nil || result.RowsAffected != 1 {
			return errors.New("order persistence failed")
		}
		return nil
	})
	if err != nil {
		return oscPersistenceFailure(order.WorkId, "confirmation")
	}
	return nil
}

func validOSCHash(value string) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == 32
}

// ReconcileOSC only reads engine state. It never recreates or dispatches a job.
func ReconcileOSC(ctx context.Context) error {
	var pending []model.CoreSqlOrder
	if err := workOrderDB().WithContext(ctx).Where("ddl_method =? AND status IN ? AND id > ?", model.DDLMethodGhost, []int{model.OrderStatusExecuting, model.OrderStatusFailed}, orders.cursor.Load()).Order("id").Limit(128).Find(&pending).Error; err != nil {
		return err
	}
	if len(pending) == 0 {
		orders.cursor.Store(0)
		return nil
	}
	client, err := calls.Client()
	if err != nil {
		return err
	}
	for _, order := range pending {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		orders.cursor.Store(uint64(order.ID))
		callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		rep, err := client.OSC(callCtx, &api.OSCRequest{Version: api.DataSourceContractVersion, JobID: order.WorkId, Operation: "status"})
		cancel()
		if err != nil || rep == nil || !rep.Ok {
			continue
		}
		if rep.State == "succeeded" {
			_ = persistOSCConfirmation(&order, "OSCReconciler", rep)
		} else if rep.State == "unknown" {
			_ = oscUpdate(order.WorkId, "OSC 结果 unknown：保留执行保护与临时表，等待证据对账，禁止重放")
		}
	}
	return nil
}
