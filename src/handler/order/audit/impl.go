package audit

import (
	"Yearning-go/src/engine"
	"Yearning-go/src/handler/common"
	"Yearning-go/src/handler/manage/flow"
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/calls"
	"Yearning-go/src/lib/dbengine"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/lib/metrics"
	"Yearning-go/src/lib/permission"
	"Yearning-go/src/lib/pusher"
	"Yearning-go/src/lib/vars"
	"Yearning-go/src/model"
	"Yearning-go/src/scheduler"
	"context"
	"encoding/json"
	"engine/api"
	"engine/dba"
	"engine/governance"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"log/slog"
	"slices"
	"strings"
	"time"
)

type workOrderExecutor interface {
	Exec(context.Context, *api.ExecRequest) (*api.ExecReply, error)
}

var (
	workOrderPermission = CanExecuteOrder
	workOrderDB         = model.DB
	workOrderClient     = func() (workOrderExecutor, error) { return calls.Client() }
)

type Confirm struct {
	SQLRevision *uint  `json:"sql_revision"`
	WorkId      string `json:"work_id"`
	BatchId     string `json:"batch_id"`
	Page        int    `json:"page"`
	Flag        int    `json:"flag"`
	Text        string `json:"text"`
	Tp          string `json:"tp"`
	SourceId    string `json:"source_id"`
	Delay       string `json:"delay"`
}

func (e *Confirm) GetTPL() []flow.Tpl {
	var order model.CoreSqlOrder
	var s model.CoreDataSource
	db := workOrderDB()
	// Only the stored order may select an approval source.
	if db.Select("source_id,username,source_revision,assigned,current_step").Where("work_id = ?", e.WorkId).Take(&order).Error != nil || db.Where("source_id = ?", order.SourceId).Take(&s).Error != nil || order.SourceRevision != "" && order.SourceRevision != model.SourceRevision(&s) {
		return nil
	}
	steps, _, err := flow.ResolveSteps(db, &s, order.Username)
	if err != nil {
		return nil
	}
	// A new grant must not automatically add an actor to an in-flight order.
	i := order.CurrentStep
	if i > 0 && i < len(steps) {
		assigned := strings.Split(order.Assigned, ",")
		steps[i].Auditor = slices.DeleteFunc(steps[i].Auditor, func(u string) bool { return !slices.Contains(assigned, u) })
	}
	return steps
}

// claimExecution 原子抢占执行权：把工单置为「执行中」(status=3) 并记录开始时间。
// from 为允许抢占的起始状态（末级审批刚通过的 2、等待执行的 5）；
// 并发触发/状态已变化时 UPDATE 命中 0 行，返回 false，调用方必须放弃执行——
// 这是防止同一工单被重复执行（双击审批、人工执行与定时 cron 撞车）的唯一闸门。
func claimExecution(ctx context.Context, order *model.CoreSqlOrder, from ...int) bool {
	if order == nil || order.WorkId == "" || len(from) == 0 {
		return false
	}
	if checkPreparedSQL(order) != nil {
		return false
	}
	if err := ensureOrderDBARequirement(order); err != nil || !dbaApprovalSatisfied(order) {
		return false
	}
	// DBA 特批条件同时写进 UPDATE 谓词，避免内存快照过期导致审批与执行竞态。
	query := workOrderDB().WithContext(ctx).Model(&model.CoreSqlOrder{}).
		Where("work_id =? AND `status` IN ? AND (requires_dba_approval = false OR (dba_approval_status = 'approved' AND TRIM(dba_approver) <> '' AND TRIM(dba_approval_reason) <> ''))", order.WorkId, from).
		Where("needs_dba_input = false OR (sql_ready = true AND sql_revision > 0 AND sql_approved_revision = sql_revision AND sql_revision = ?)", order.SQLRevision)
	updates := map[string]interface{}{
		"status":       model.OrderStatusExecuting,
		"execute_time": time.Now().Format("2006-01-02 15:04"),
	}
	if order.QueueOwner != "" {
		query = query.Where("queue_state = 'claimed' AND queue_owner = ? AND queue_hash = ?", order.QueueOwner, scheduler.Fingerprint(order))
		updates["queue_state"], updates["queue_reason"] = "running", "正在执行"
	} else {
		query = query.Where("queue_state NOT IN ?", []string{"queued", "sequenced", "claimed", "running", "unknown", "cancelling"})
	}
	if order.BatchId != "" {
		query = query.Where("NOT EXISTS (SELECT 1 FROM (SELECT id, batch_id, status FROM core_sql_orders) AS preceding WHERE preceding.batch_id = ? AND preceding.id < ? AND preceding.status <> ?)", order.BatchId, order.ID, model.OrderStatusFinished)
	}
	res := query.Updates(updates)
	return res.Error == nil && res.RowsAffected == 1
}

// dbaApprovalSatisfied keeps the DBA approval invariant in one place. A required approval
// is only satisfied by an approved status with the approver and reason recorded.
func dbaApprovalSatisfied(order *model.CoreSqlOrder) bool {
	if order == nil || !order.RequiresDBAApproval {
		return true
	}
	if order.RiskLevel > 0 && strings.TrimSpace(order.Username) == strings.TrimSpace(order.DBAApprover) {
		return false
	}
	return dba.Valid(&api.DBAApproval{
		Approved: order.DBAApprovalStatus == "approved",
		Approver: order.DBAApprover,
		Reason:   order.DBAApprovalReason,
	})
}

// FinalizeExecution 执行收尾：已抢占（status=3）的工单按结果置 1（完成）或 4（失败）。
// 带 status=3 守卫，避免覆盖执行期间被其他操作改写的状态。
func FinalizeExecution(workId string, execErr error) {
	err := orders.Finalize(workId, execErr)
	if err != nil {
		metrics.AuditPersistenceFailuresTotal.Inc()
		slog.Error("order_finalize_failed", "order_id", workId)
	}
}

// executeClaimedOrder commits a durable intent for manual, final approval and
// batch callers. A true result means queued; only the worker dispatches it.
func executeClaimedOrder(order *model.CoreSqlOrder, actor string, from ...int) (bool, error) {
	err := QueueOrder(order, actor, 0, "", from...)
	return err == nil, err
}

// Admission and final authorization precede the guarded transition to running.
func executeAdmittedOrder(ctx context.Context, order *model.CoreSqlOrder, actor string, maxAffectRows uint32, from ...int) (oscAsync bool, err error) {
	release, err := orders.Admit(ctx, order, actor)
	if err != nil {
		return false, err
	}
	defer func() {
		if !oscAsync {
			release()
		}
	}()

	if actor != "DelayScheduler" && actor != "AutoTask Robot" && !workOrderPermission(order.WorkId, actor) {
		return false, errors.New("工单操作权限已变化，禁止执行")
	}
	if (actor == "DelayScheduler" || actor == "AutoTask Robot") && !workOrderPermission(order.WorkId, order.Username) {
		return false, errors.New("申请人的数据源权限已撤销，禁止自动执行")
	}

	if err := checkPreparedSQL(order); err != nil {
		return false, err
	}
	if err := ensureOrderDBARequirement(order); err != nil {
		return false, err
	}
	if order != nil && !dbaApprovalSatisfied(order) {
		return false, errors.New("高危操作尚未完成 DBA 特批")
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if !claimExecution(ctx, order, from...) {
		return false, errors.New(i18n.DefaultLang.Load(i18n.ER_ORDER_EXECUTING_CONFLICT))
	}
	oscAsync, err = executeWorkOrderContext(ctx, order, actor, maxAffectRows)
	if !oscAsync && errors.Is(err, governance.ErrBusy) && order.QueueOwner != "" {
		if waitErr := workOrderDB().Transaction(func(tx *gorm.DB) error {
			var records []model.CoreSqlRecord
			if err := tx.Where("work_id = ?", order.WorkId).Find(&records).Error; err != nil {
				return err
			}
			if err := scheduler.CheckExecutionRecords(records); err != nil {
				return err
			}
			result := tx.Model(&model.CoreSqlOrder{}).Where("work_id = ? AND status = ? AND queue_owner = ?", order.WorkId, model.OrderStatusExecuting, order.QueueOwner).Updates(map[string]any{"status": model.OrderStatusWaiting, "queue_state": "queued", "queue_reason": "引擎资源繁忙，等待名额后重试；已确认未派发", "queue_after": time.Now().Add(time.Minute).Format("2006-01-02 15:04"), "queue_owner": ""})
			return result.Error
		}); waitErr == nil {
			return false, err
		}
	}
	if !oscAsync {
		FinalizeExecution(order.WorkId, err)
	}
	return oscAsync, err
}

// isAuditor 精确匹配审批人（trim 后整名相等）。
// 原实现用 strings.Contains(所有审批人拼接串, user) 做子串匹配，
// 用户名是他人审批人前缀/子串时会越权通过校验。
func isAuditor(auditors []string, user string) bool {
	for _, a := range auditors {
		if strings.TrimSpace(a) == user {
			return true
		}
	}
	return false
}

func ExecuteOrder(u *Confirm, user string) common.Resp {
	var order model.CoreSqlOrder
	model.DB().Where("work_id =?", u.WorkId).First(&order)

	if order.WorkId == "" {
		return common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ORDER_NOT_SEARCH))
	}
	if order.NeedsDBAInput && (u.SQLRevision == nil || *u.SQLRevision != order.SQLRevision) {
		return common.ERR_COMMON_TEXT_MESSAGE("SQL 修订版本已变化，请刷新并核对当前 SQL 后执行")
	}
	// 对外执行入口只受理「已审批通过、等待执行」(status=5)的工单。
	// 不允许 status=2（审核中）从这里执行——那等于让申请人绕过审批直接执行；
	// 末级审批通过后的立即执行在 MultiAuditOrder 内部以 from=2 走 executeClaimedOrder。
	if order.Status != model.OrderStatusWaiting {
		return common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_ORDER_NOT_EXECUTABLE))
	}
	after, err := executionTime(u.Delay)
	if err != nil {
		return common.ERR_COMMON_MESSAGE(err)
	}
	if after != "" && order.ProductionApprover == "" {
		return common.ERR_COMMON_TEXT_MESSAGE("仅支持在生产系统管理员节点设置定时执行")
	}
	if err := QueueOrder(&order, user, 0, after, model.OrderStatusWaiting); err != nil {
		slog.Error("order_execution_request_failed", "order_id", order.WorkId)
		return common.ERR_COMMON_MESSAGE(err)
	}
	if after != "" {
		return common.SuccessPayLoadToMessage("已安排定时执行：" + after + "（服务器时间）")
	}
	return common.SuccessPayLoadToMessage("已提交持久执行队列，等待原因见工单状态")
}

// withTxMode 工单级事务模式覆写：tx=1 时强制 DML 走事务（引擎按 DmlTransaction
// 开事务），优先级高于规则集的同名开关，覆盖执行/重试/定时/批次全链路。
// 必须返回拷贝：ruleId=0 时 CheckDataSourceRuleSet 返回全局规则单例（model.GloRole.Load()），
// 原地修改会把覆写泄漏给之后的所有请求。浅拷贝即可，RuleLevel map 只读共享。
func withTxMode(rule *engine.AuditRole, tx uint) *engine.AuditRole {
	if rule == nil || tx != 1 {
		return rule
	}
	copied := *rule
	copied.DMLTransaction = true
	return &copied
}

// execContext 按分钟限制执行时间，零值仅继承上游取消信号。
func execContext(parent context.Context) (context.Context, context.CancelFunc) {
	timeout := time.Duration(model.C.General.ExecTimeoutMinutes) * time.Minute
	if model.C.General.ExecTimeoutMinutes == 0 {
		return context.WithCancel(parent)
	}
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	return context.WithTimeout(parent, timeout)
}

// Only the queue worker may dispatch. An asynchronous OSC owns its own finalization.
func executeWorkOrderContext(parent context.Context, order *model.CoreSqlOrder, actor string, maxAffectRows uint32) (oscAsync bool, err error) {
	var source model.CoreDataSource
	if order == nil || order.WorkId == "" {
		return false, errors.New(i18n.DefaultLang.Load(i18n.ORDER_NOT_SEARCH))
	}
	if err := checkPreparedSQL(order); err != nil {
		return false, err
	}
	if order.NeedsDBAInput {
		var current model.CoreSqlOrder
		if err := workOrderDB().Where("work_id = ?", order.WorkId).First(&current).Error; err != nil {
			return false, errors.New("无法核实当前 SQL 修订版本，禁止派发")
		}
		if err := checkPreparedSQL(&current); err != nil {
			return false, err
		}
		if current.Status != model.OrderStatusExecuting || current.SQLRevision != order.SQLRevision {
			return false, errors.New("工单未获得当前 SQL 版本的执行权")
		}
	}
	start := time.Now()
	defer func() {
		panicked := recover()
		result := "success"
		if err != nil || panicked != nil {
			result = "failed"
		}
		if oscAsync {
			result = "delegated"
		} else {
			tp := "ddl"
			if order.Type == vars.DML {
				tp = "dml"
			}
			metrics.OrdersTotal.With(tp, result).Inc()
			metrics.OrderExecDuration.Observe(time.Since(start))
		}
		slog.Info("order_execution_completed", "order_id", order.WorkId, "source_id", order.SourceId, "result", result, "duration_ms", time.Since(start).Milliseconds(), "panic", panicked != nil)
		if panicked != nil {
			panic(panicked)
		}
	}()
	if err := workOrderDB().Model(model.CoreDataSource{}).Where("source_id =?", order.SourceId).First(&source).Error; err != nil {
		return false, fmt.Errorf("读取工单数据源失败: %w", err)
	}
	if err := validateBoundSource(workOrderDB(), order, &source, actor); err != nil {
		return false, err
	}
	if model.ProtectedSource(&source) {
		if err := verifyProductionSessions(parent, order, actor); err != nil {
			return false, err
		}
	}
	if err := ValidateDDLMethod(order, &source); err != nil {
		return false, err
	}
	if order.NeedsDBAInput {
		if err := dba.ValidateSQLOrderType(dbengine.For(source.DBType).Kind(), order.SQL, order.Type); err != nil {
			return false, err
		}
	}
	// Recheck the actual content before gh-ost, engine connections or dispatch.
	if err := syncDBARequirement(order, &source); err != nil {
		return false, err
	}
	if !dbaApprovalSatisfied(order) {
		return false, errors.New("高危操作尚未完成 DBA 特批")
	}
	// 所有数据源统一走引擎 Exec：MongoDB / Redis 由引擎的 execCommand 分支执行
	// （硬保底 → 连接 → 前镜像 → 命令执行），SQL 由引擎的拆分执行路径处理；
	// 落库（core_sql_records / core_rollbacks / 流程明细）由本函数按 Records/Rollback 统一写。
	_, rule, err := factory.CheckDataSourceRuleSet(&source)
	if err != nil {
		return false, err
	}
	if rule == nil {
		return false, errors.New("工单数据源规则不存在")
	}
	// 工单勾选了事务模式 → 覆写规则的 DMLTransaction（见 withTxMode 的拷贝说明）
	rule = withTxMode(rule, order.TxMode)
	wireSource, err := calls.DataSourceToAPI(&source)
	if err != nil {
		return false, err
	}
	policy := dbengine.For(source.DBType).Policy()

	if source.DBType == model.DBTypeHBase {
		p := permission.NewPermissionService(workOrderDB())
		if !p.Equal(&permission.Control{User: order.Username, Kind: order.Type, SourceId: order.SourceId}) || !p.CanApproveDBA(order.DBAApprover) {
			return false, errors.New("HBase 申请人或特批人授权已失效")
		}
		// Exec re-parses the command and checks live evidence on the mutation connection.
		if err := dbengine.For(source.DBType).ValidateChange(&source, order.SQL, order.Type); err != nil {
			return false, err
		}
		if err := checkChangeText(parent, order.SQL); err != nil {
			return false, err
		}
	}
	if policy.Retry != dbengine.RetryByEvidence {
		return false, errors.New("数据源引擎未声明执行保护策略，禁止派发")
	}
	// gh-ost 仅按工单明确选择执行，失败时禁止改用原生执行。
	if order.DDLMethod == model.DDLMethodGhost {
		return RunOSC(order, &source, actor, rule)
	}

	client, err := workOrderClient()
	if err != nil {
		return false, err
	}
	wireRules := engine.AuditRoleToAPI(rule)
	var authorization *api.ExecutionAuthorization
	if policy.ApprovalBinding {
		if err := json.Unmarshal(order.ExecutionAuthorization, &authorization); err != nil {
			return false, errors.New("缺少完整内容审批，请重新审批")
		}
		if err := api.ValidateAuthorization(calls.OrderToAPI(order), wireSource, wireRules, authorization, time.Now()); err != nil {
			return false, err
		}
	}
	if policy.GlobalRowLimit && !policy.ApprovalBinding &&
		maxAffectRows > 0 && (wireRules.MaxAffectRows == 0 || maxAffectRows < wireRules.MaxAffectRows) {
		wireRules.MaxAffectRows = maxAffectRows
	}
	marker, err := prepareExecution(workOrderDB(), order, source.DBType, wireRules)
	if err != nil {
		return false, err
	}
	ctx, cancel := execContext(parent)
	defer cancel()
	var dbaApproval *api.DBAApproval
	if order.RequiresDBAApproval {
		dbaApproval = &api.DBAApproval{
			Approved: true,
			Approver: order.DBAApprover,
			Reason:   order.DBAApprovalReason,
		}
	}
	slog.Info("order_execution_started", "order_id", order.WorkId, "source_id", order.SourceId, "accepted", order.Status == model.OrderStatusExecuting)
	rep, err := client.Exec(ctx, &api.ExecRequest{
		Actor:         actor,
		Authorization: authorization,
		Order:         calls.OrderToAPI(order),
		RuleSet:       wireRules,
		MaxAffectRows: maxAffectRows,
		Source:        wireSource,
		DBAApproval:   dbaApproval,
	})

	execErr := calls.CombineReplyErr(rep, err)
	if rep == nil && execErr == nil {
		execErr = errors.New("引擎未返回执行结果，执行状态未知")
	}
	if rep != nil && !rep.Ok && execErr == nil {
		execErr = errors.New("引擎执行失败")
	}
	if marker != nil && execErr == nil && rep.ExecutionState != "succeeded" {
		execErr = errors.New("执行结果未确认成功，请人工核对执行状态")
	}

	if saveErr := persistExecution(workOrderDB(), order, actor, rep, execErr, err != nil || rep == nil, marker); saveErr != nil {
		metrics.AuditPersistenceFailuresTotal.Inc()
		slog.Error("order_result_persistence_failed", "order_id", order.WorkId, "source_id", order.SourceId)
		return false, errors.Join(execErr, fmt.Errorf("工单执行结果落库失败，禁止自动重试: %w", saveErr))
	}
	if rep == nil {
		return false, execErr
	}
	if rep.ExecutionState == "not_started" && strings.Contains(rep.Error, governance.ErrBusy.Error()) {
		execErr = errors.Join(execErr, governance.ErrBusy)
	}

	return false, execErr
}

// prepareExecution serializes even automatic callers on the order row. An unknown
// marker must commit before dispatch, and survives any failure to store the reply.
func prepareExecution(db *gorm.DB, order *model.CoreSqlOrder, kind int, rules *api.AuditRole) (*model.CoreSqlRecord, error) {
	marker := &model.CoreSqlRecord{
		SQLRevision: order.SQLRevision,
		WorkId:      order.WorkId, SQL: order.SQL, State: "unknown", ExecutionState: "unknown", AttemptState: "unknown",
		Time: time.Now().Format("2006-01-02 15:04"),
	}
	version, namespace := dbengine.RuleSnapshot(dbengine.For(kind), rules)
	marker.RuleVersion = version
	if namespace != nil {
		snapshot, err := json.Marshal(namespace)
		if err != nil {
			return nil, fmt.Errorf("记录工单实际执行规则失败: %w", err)
		}
		marker.RulesSnapshot = model.JSON(snapshot)
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		var current model.CoreSqlOrder
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("work_id =?", order.WorkId).First(&current).Error; err != nil {
			return err
		}
		if kind == model.DBTypeHBase && !sameHBaseApproval(&current, order) {
			return errors.New("HBase 工单或授权已变化")
		}
		var records []model.CoreSqlRecord
		if err := tx.Where("work_id =?", order.WorkId).Find(&records).Error; err != nil {
			return err
		}
		if len(records) > 0 || order.Status == model.OrderStatusFailed || current.Status == model.OrderStatusFailed || current.Status == model.OrderStatusFinished {
			if err := scheduler.CheckExecutionRecords(records); err != nil {
				return err
			}
		}
		return tx.Create(marker).Error
	})
	if err != nil {
		return nil, fmt.Errorf("工单执行保护失败: %w", err)
	}
	return marker, nil
}

func normalizedExecutionState(state string) string {
	switch state {
	case "not_started", "succeeded", "failed", "partial", "unknown", "rolled_back":
		return state
	default:
		return "unknown"
	}
}

func persistExecution(db *gorm.DB, order *model.CoreSqlOrder, actor string, rep *api.ExecReply, execErr error, uncertain bool, marker *model.CoreSqlRecord) error {
	guarded := marker != nil
	outcome := api.ExecReply{}
	if rep != nil {
		outcome = *rep
	}
	uncertain = guarded && uncertain
	if guarded {
		outcome.ExecutionState = normalizedExecutionState(outcome.ExecutionState)
	}
	if uncertain {
		outcome.ExecutionState, outcome.Affected, outcome.AffectedKnown, outcome.AffectUnit = "unknown", 0, false, ""
	}
	records := make([]model.CoreSqlRecord, 0)
	rollbacks := make([]model.CoreRollback, 0)
	if rep != nil {
		for _, r := range rep.Records {
			record := model.CoreSqlRecord{WorkId: order.WorkId, SQLRevision: order.SQLRevision, Time: time.Now().Format("2006-01-02 15:04")}
			if r != nil {
				if len(r.Findings) > 0 {
					data, err := json.Marshal(r.Findings)
					if err != nil {
						return err
					}
					record.Findings = data
				}
				if len(r.Plan) > 0 {
					record.Plan = append(model.JSON(nil), r.Plan...)
				}
				record.SQL, record.State, record.Affectrow, record.Error = r.Sql, r.Status, uint(r.AffectRows), r.Error
				record.ExecutionState, record.Affected, record.AffectedKnown, record.AffectUnit = r.ExecutionState, r.Affected, r.AffectedKnown, r.AffectUnit
				if r.Status == "已执行" && r.Rollback != "" {
					rollbacks = append(rollbacks, model.CoreRollback{WorkId: order.WorkId, SQL: r.Rollback})
				}
			}
			if guarded {
				record.ExecutionState = normalizedExecutionState(record.ExecutionState)
			}
			if uncertain {
				record.ExecutionState, record.Affected, record.AffectedKnown, record.AffectUnit = "unknown", 0, false, ""
			}
			records = append(records, record)
		}
		for _, sql := range rep.Rollback {
			if sql != "" {
				rollbacks = append(rollbacks, model.CoreRollback{WorkId: order.WorkId, SQL: sql})
			}
		}
	}
	if outcome.RecoveryPlan != "" {
		rollbacks = append(rollbacks, model.CoreRollback{WorkId: order.WorkId, RecoveryPlan: outcome.RecoveryPlan})
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if marker != nil {
			result := *marker
			result.ExecutionState, result.State = outcome.ExecutionState, outcome.ExecutionState
			result.Affected, result.AffectedKnown, result.AffectUnit = outcome.Affected, outcome.AffectedKnown, outcome.AffectUnit
			// Reuse the committed guard so the reply adds no duplicate SQL or count.
			if len(records) > 0 {
				result = records[0]
				result.ID = marker.ID
				records = records[1:]
			}
			result.RuleVersion, result.RulesSnapshot = marker.RuleVersion, marker.RulesSnapshot
			result.AttemptState = outcome.ExecutionState
			if execErr != nil && result.Error == "" {
				result.Error = execErr.Error()
			}
			saved := tx.Model(marker).Select("sql", "sql_revision", "state", "affectrow", "time", "error", "execution_state", "affected", "affected_known", "affect_unit", "attempt_state", "rule_version", "rules_snapshot", "findings", "plan").Updates(&result)
			if saved.Error != nil {
				return saved.Error
			}
			if saved.RowsAffected != 1 {
				return errors.New("工单执行结果保护记录更新失败")
			}
		}
		if len(records) > 0 {
			if err := tx.Create(&records).Error; err != nil {
				return err
			}
		}
		if len(rollbacks) > 0 {
			if err := tx.Create(&rollbacks).Error; err != nil {
				return err
			}
		}
		if rep != nil && rep.Ok && execErr == nil {
			return tx.Create(&model.CoreWorkflowDetail{WorkId: order.WorkId, Username: actor,
				Time: time.Now().Format("2006-01-02 15:04"), Action: i18n.DefaultLang.Load(i18n.ORDER_EXECUTE_STATE)}).Error
		}
		return nil
	})
}

// retryExecutionSQL requires proof that the entire attempt never started.
func retryExecutionSQL(db *gorm.DB, order *model.CoreSqlOrder, _ bool) (string, error) {
	var source model.CoreDataSource
	if err := db.Where("source_id =?", order.SourceId).First(&source).Error; err != nil {
		return "", err
	}
	if dbengine.For(source.DBType).Policy().Retry != dbengine.RetryByEvidence {
		return "", errors.New("数据源引擎不支持自动重试或跳过")
	}
	var records []model.CoreSqlRecord
	if err := db.Where("work_id =?", order.WorkId).Order("id asc").Find(&records).Error; err != nil {
		return "", err
	}
	if err := scheduler.CheckExecutionRecords(records); err != nil {
		return "", err
	}
	return order.SQL, nil
}

// SkipAndContinue 仅在整个工单明确未开始执行时重新派发完整命令。
// 已发送或结果未知的语句必须人工核对并另行提单，不按 SQL 文本推断可跳过部分。
func SkipAndContinue(u *Confirm, user string) common.Resp {
	var order model.CoreSqlOrder
	workOrderDB().Where("work_id =?", u.WorkId).First(&order)
	if order.WorkId == "" {
		return common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ORDER_NOT_SEARCH))
	}
	if order.Status != model.OrderStatusFailed {
		return common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_ORDER_NOT_RETRYABLE))
	}
	if err := ensureOrderDBARequirement(&order); err != nil {
		return common.ERR_COMMON_MESSAGE(err)
	}
	if !dbaApprovalSatisfied(&order) {
		return common.ERR_COMMON_TEXT_MESSAGE("高危操作尚未完成 DBA 特批")
	}
	remain, err := retryExecutionSQL(workOrderDB(), &order, true)
	if err != nil {
		return common.ERR_COMMON_MESSAGE(err)
	}
	continueOrder := order
	continueOrder.SQL = remain
	oscAsync, err := executeClaimedOrder(&continueOrder, user, model.OrderStatusFailed)
	if err != nil {
		slog.Error("order_skip_failed", "order_id", order.WorkId)
		return common.ERR_COMMON_MESSAGE(err)
	}
	workOrderDB().Create(&model.CoreWorkflowDetail{
		WorkId:   order.WorkId,
		Username: user,
		Time:     time.Now().Format("2006-01-02 15:04"),
		Action:   i18n.DefaultLang.Load(i18n.ORDER_SKIP_MESSAGE),
	})
	if oscAsync {
		return common.SuccessPayLoadToMessage("已提交持久执行队列，等待原因见工单状态")
	}
	return common.SuccessPayLoadToMessage(i18n.DefaultLang.Load(i18n.ORDER_EXECUTE_STATE))
}

// RetryOrder 仅在所有执行证据均为 not_started 时重新派发完整命令。
// 抢占与其它入口共用防重复闸门；unknown、历史记录或 OSC 记录均不允许自动续跑。
func RetryOrder(u *Confirm, user string) common.Resp {
	var order model.CoreSqlOrder
	workOrderDB().Where("work_id =?", u.WorkId).First(&order)
	if order.WorkId == "" {
		return common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ORDER_NOT_SEARCH))
	}
	if order.Status != model.OrderStatusFailed {
		return common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_ORDER_NOT_RETRYABLE))
	}
	if err := ensureOrderDBARequirement(&order); err != nil {
		return common.ERR_COMMON_MESSAGE(err)
	}
	if !dbaApprovalSatisfied(&order) {
		return common.ERR_COMMON_TEXT_MESSAGE("高危操作尚未完成 DBA 特批")
	}
	remain, err := retryExecutionSQL(workOrderDB(), &order, false)
	if err != nil {
		return common.ERR_COMMON_MESSAGE(err)
	}
	// 只替换 SQL 内容重走统一执行链路；工单本身仍是原工单（编号/审批流/权限不变）
	retry := order
	retry.SQL = remain
	oscAsync, err := executeClaimedOrder(&retry, user, model.OrderStatusFailed)
	if err != nil {
		slog.Error("order_retry_failed", "order_id", order.WorkId)
		return common.ERR_COMMON_MESSAGE(err)
	}
	workOrderDB().Create(&model.CoreWorkflowDetail{
		WorkId:   order.WorkId,
		Username: user,
		Time:     time.Now().Format("2006-01-02 15:04"),
		Action:   i18n.DefaultLang.Load(i18n.ORDER_RETRY_MESSAGE),
	})
	if oscAsync {
		return common.SuccessPayLoadToMessage("已提交持久执行队列，等待原因见工单状态")
	}
	return common.SuccessPayLoadToMessage(i18n.DefaultLang.Load(i18n.ORDER_EXECUTE_STATE))
}

// MarkOrderFinished 手动标记完成：SQL 由 DBA 在平台外自行处理（如引擎暂不支持的特殊
// 数据库、需人工介入的修复），在平台里把工单直接置为完成并留痕。这是给 DBA 的灵活性
// 出口，因此权限收紧为**当前审批人或超管**（不含提交人——提交人单方面关单会让审批
// 流失去可见性）；必须填写处理说明，写入流程流水与评论便于审计。
// 允许的起始状态：2 审核中 / 4 失败 / 5 待执行；已终结状态（0/1/6）与执行中（3）不可标记。
func MarkOrderFinished(u *Confirm, user string) common.Resp {
	if strings.TrimSpace(u.Text) == "" {
		return common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_ORDER_MARK_NO_TEXT))
	}
	var od model.CoreSqlOrder
	model.DB().Model(model.CoreSqlOrder{}).
		Where("work_id =?", u.WorkId).First(&od)
	if od.WorkId == "" {
		return common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ORDER_NOT_SEARCH))
	}
	if od.NeedsDBAInput && (u.SQLRevision == nil || *u.SQLRevision != od.SQLRevision) {
		return common.ERR_COMMON_TEXT_MESSAGE("SQL 修订版本已变化，请刷新并核对当前 SQL 后标记完成")
	}
	if err := checkPreparedSQL(&od); err != nil {
		return common.ERR_COMMON_MESSAGE(err)
	}
	if err := ensureOrderDBARequirement(&od); err != nil {
		return common.ERR_COMMON_MESSAGE(err)
	}
	if !dbaApprovalSatisfied(&od) {
		return common.ERR_COMMON_TEXT_MESSAGE("高危操作尚未完成 DBA 特批")
	}
	var target model.CoreDataSource
	if workOrderDB().Where("source_id = ?", od.SourceId).Take(&target).Error != nil || model.ProtectedSource(&target) || od.TestExempt || od.ProductionApprover != "" {
		return common.ERR_COMMON_TEXT_MESSAGE("该工单仅允许在平台内执行")
	}
	if !permission.IsSuperUser(user) {
		return common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_ORDER_MARK_PERMISSION))
	}
	switch od.Status {
	case model.OrderStatusAuditing, model.OrderStatusFailed, model.OrderStatusWaiting:
	default:
		return common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_ORDER_NOT_MARKABLE))
	}
	// 状态迁移带原状态守卫，与撤销/执行等并发操作互斥
	query := model.DB().Model(model.CoreSqlOrder{}).
		Where("work_id =? AND `status` IN ? AND (requires_dba_approval = false OR (dba_approval_status = 'approved' AND TRIM(dba_approver) <> '' AND TRIM(dba_approval_reason) <> ''))", u.WorkId, []int{model.OrderStatusAuditing, model.OrderStatusFailed, model.OrderStatusWaiting}).
		Where("needs_dba_input = false OR (sql_ready = true AND sql_revision > 0 AND sql_approved_revision = sql_revision AND sql_revision = ?)", od.SQLRevision).
		Where("queue_state NOT IN ?", []string{"queued", "sequenced", "claimed", "running", "unknown", "cancelling"})
	if od.BatchId != "" {
		if !workOrderPermission(od.WorkId, user) {
			return common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_ORDER_MARK_PERMISSION))
		}
		query = query.Where("status IN ?", []int{model.OrderStatusWaiting, model.OrderStatusFailed}).Where("NOT EXISTS (SELECT 1 FROM (SELECT id, batch_id, status FROM core_sql_orders) AS preceding WHERE preceding.batch_id = ? AND preceding.id < ? AND preceding.status <> ?)", od.BatchId, od.ID, model.OrderStatusFinished)
	}
	res := query.Updates(map[string]interface{}{"status": model.OrderStatusFinished, "execute_time": time.Now().Format("2006-01-02 15:04")})
	if res.Error != nil || res.RowsAffected != 1 {
		return common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_ORDER_NOT_MARKABLE))
	}
	action := fmt.Sprintf(i18n.DefaultLang.Load(i18n.ORDER_MARK_MESSAGE), u.Text)
	model.DB().Create(&model.CoreWorkflowDetail{
		WorkId:   u.WorkId,
		Username: user,
		Time:     time.Now().Format("2006-01-02 15:04"),
		Action:   action,
	})
	model.DB().Create(&model.CoreOrderComment{
		WorkId:   u.WorkId,
		Username: user,
		Content:  action,
		Time:     time.Now().Format("2006-01-02 15:04"),
	})
	pusher.NewMessagePusher(u.WorkId).Order().OrderBuild(pusher.ExecuteStatus).Push()
	return common.SuccessPayLoadToMessage(i18n.DefaultLang.Load(i18n.ORDER_MARK_STATE))
}

// moveToWaiting 末级审批通过后转入「等待执行」(status=5)：带 status=2 守卫，
// 与撤销/驳回/重复同意等并发操作互斥；命中 0 行说明状态已被改变，调用方报幂等错误。
func moveToWaiting(workId string) bool {
	res := model.DB().Model(model.CoreSqlOrder{}).
		Where("work_id =? AND `status` =?", workId, model.OrderStatusAuditing).
		Updates(map[string]interface{}{"status": model.OrderStatusWaiting})
	return res.Error == nil && res.RowsAffected == 1
}

func MultiAuditOrder(req *Confirm, user string) common.Resp {
	var reviewed model.CoreSqlOrder
	if err := workOrderDB().Where("work_id = ?", req.WorkId).First(&reviewed).Error; err != nil {
		return common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ORDER_NOT_SEARCH))
	}
	if reviewed.TestExempt || req.Flag < 1 || reviewed.CurrentStep != req.Flag || reviewed.Status != model.OrderStatusAuditing {
		return common.ERR_COMMON_TEXT_MESSAGE("该工单不处于审核中")
	}
	if reviewed.NeedsDBAInput {
		var target model.CoreDataSource
		if workOrderDB().Where("source_id = ?", reviewed.SourceId).Take(&target).Error != nil || model.ProtectedSource(&target) || model.TestChangeExempt(&target) {
			return common.ERR_COMMON_TEXT_MESSAGE("请按当前数据源流程重新提交完整工单")
		}
	}
	if reviewed.NeedsDBAInput && (req.SQLRevision == nil || *req.SQLRevision != reviewed.SQLRevision || reviewed.Status != model.OrderStatusAuditing || reviewed.CurrentStep != req.Flag) {
		return common.ERR_COMMON_TEXT_MESSAGE("SQL 修订版本或审批层级已变化，请刷新并核对当前 SQL 后重新审批")
	}
	if assigned, isExecute, ok := isNotIdempotent(req, user); ok {
		if isExecute {
			// 末级审批通过：带延迟执行时间(delay!='none')的工单进入"等待延迟执行"(status=5)，
			// 由延迟调度 cron 到点触发；普通工单立即执行。
			var od model.CoreSqlOrder
			model.DB().Model(model.CoreSqlOrder{}).Where("work_id =?", req.WorkId).First(&od)
			if od.WorkId == "" {
				return common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ORDER_NOT_SEARCH))
			}
			if od.NeedsDBAInput && (req.SQLRevision == nil || *req.SQLRevision != od.SQLRevision) {
				return common.ERR_COMMON_TEXT_MESSAGE("SQL 修订版本已变化，请刷新并核对当前 SQL 后重新审批")
			}
			if od.NeedsDBAInput && !od.SQLReady {
				return finishExampleApproval(&od, user, req.Flag)
			}
			if od.NeedsDBAInput && od.SQLPreparedBy == user {
				return common.ERR_COMMON_TEXT_MESSAGE("SQL 修订人不能进行最终审批，请由审批链中的其他审批人确认")
			}
			if od.RiskLevel > 0 && !dbaApprovalSatisfied(&od) {
				return common.ERR_COMMON_TEXT_MESSAGE("请先完成当前变更的 DBA 特批")
			}
			if err := bindOrderApproval(&od, user, req.Flag); err != nil {
				return common.ERR_COMMON_MESSAGE(err)
			}
			var target model.CoreDataSource
			if err := workOrderDB().Where("source_id = ?", od.SourceId).First(&target).Error; err != nil {
				return common.ERR_COMMON_MESSAGE(err)
			}
			if model.ProtectedSource(&target) {
				return approveProduction(&od, &target, user, req.Flag)
			}
			if od.SourceRevision != "" && model.SourceRevision(&target) != od.SourceRevision {
				return common.ERR_COMMON_TEXT_MESSAGE("目标配置已变化，请重新提单")
			}
			if od.NeedsDBAInput {
				return finishExampleApproval(&od, user, req.Flag)
			}
			// 项目级工单（批量）不默认自动执行：末级审批通过后统一停在「等待执行」(status=5)，
			// 由人工逐条执行或在批次页手动批量执行，避免审批通过瞬间多条子工单同时压向数据库
			if od.BatchId != "" || od.AssistantOrigin {
				return waitingOrConflict(req.WorkId, i18n.ORDER_AGREE_WAIT_MANUAL)
			}
			// 执行方式由工单填写时的 delay 决定：manual=人工执行、具体时间=定时执行、
			// none/空=审批通过即执行（全局「人工执行」开关打开时也会停在这里等人工）。
			switch {
			case od.Delay == "manual":
				return waitingOrConflict(req.WorkId, i18n.ORDER_AGREE_WAIT_MANUAL)
			case od.Delay == "handled":
				// 兼容路径：「人工处理」模式已并入「人工执行」（提交侧归一化），
				// 仅服务归一化前创建的存量工单；行为与 manual 一致（DBA 平台外
				// 处理后用「标记完成」收口）
				return waitingOrConflict(req.WorkId, i18n.ORDER_AGREE_WAIT_HANDLED)
			case od.Delay != "" && od.Delay != "none":
				if err := QueueOrder(&od, user, 0, od.Delay, model.OrderStatusAuditing); err != nil {
					return common.ERR_COMMON_MESSAGE(err)
				}
				return common.SuccessPayLoadToMessage("已提交持久定时执行队列")
			case model.GloOther.Load().ManualExecute:
				return waitingOrConflict(req.WorkId, i18n.ORDER_AGREE_WAIT_MANUAL)
			}
			// 立即执行：此刻工单仍是审核中(status=2)，从这里原子抢占(2→3)后执行。
			// 抢占失败说明状态已被并发操作改变（如撤销/重复同意），直接报冲突。
			oscAsync, err := executeClaimedOrder(&od, user, model.OrderStatusAuditing)
			if err != nil {
				return common.ERR_COMMON_MESSAGE(err)
			}
			if oscAsync {
				return common.SuccessPayLoadToMessage("已提交持久执行队列，等待原因见工单状态")
			}
			return common.SuccessPayLoadToMessage(i18n.DefaultLang.Load(i18n.ORDER_EXECUTE_STATE))
		}
		// 中间级同意：WHERE 带 status=2（仅审核中的工单可推进）且 current_step=flag
		// （审批层级与请求一致），重放已通过的层级、推进已终结的工单都会命中 0 行
		res := model.DB().Model(model.CoreSqlOrder{}).
			Where("work_id =? AND `status` =? AND current_step =?", req.WorkId, model.OrderStatusAuditing, req.Flag).
			Where("sql_revision = ?", reviewed.SQLRevision).
			Updates(&model.CoreSqlOrder{CurrentStep: req.Flag + 1, Assigned: strings.Join(assigned, ",")})
		if res.Error != nil || res.RowsAffected != 1 {
			return common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ORDER_NOT_SEARCH))
		}
		model.DB().Create(&model.CoreWorkflowDetail{
			WorkId:   req.WorkId,
			Username: user,
			Time:     time.Now().Format("2006-01-02 15:04"),
			Action:   fmt.Sprintf(i18n.DefaultLang.Load(i18n.ORDER_AGREE_MESSAGE), strings.Join(assigned, " ")),
		})
		pusher.NewMessagePusher(req.WorkId).Order().OrderBuild(pusher.NextStepStatus).Push()
		return common.SuccessPayLoadToMessage(i18n.DefaultLang.Load(i18n.ORDER_AGREE_STATE))
	}
	return common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ORDER_NOT_SEARCH))
}

// waitingOrConflict 末级审批后转入等待执行；状态被并发改变时报幂等错误
func waitingOrConflict(workId string, successKey int) common.Resp {
	if !moveToWaiting(workId) {
		return common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ORDER_NOT_SEARCH))
	}
	return common.SuccessPayLoadToMessage(i18n.DefaultLang.Load(successKey))
}

// RejectOrder 驳回：仅当前层级审批人可驳回「审核中」(status=2)的工单。
// 审批层级取工单自身的 current_step——历史实现取请求体的 flag，而前端驳回请求不带 flag
// （恒为 0），校验落在流程第 0 步「提交人」占位文案上，驳回实际从未生效过。
// 状态迁移带 status=2 守卫并检查命中行数，已终结工单不再产生幻影流水/评论/邮件。
func RejectOrder(req *Confirm, user string) common.Resp {
	var od model.CoreSqlOrder
	model.DB().Model(model.CoreSqlOrder{}).Select("work_id, status, current_step").
		Where("work_id =?", req.WorkId).First(&od)
	if od.WorkId == "" || od.Status != model.OrderStatusAuditing {
		return common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ORDER_NOT_SEARCH))
	}
	tpl := req.GetTPL()
	if od.CurrentStep < 1 || od.CurrentStep >= len(tpl) || !isAuditor(tpl[od.CurrentStep].Auditor, user) {
		return common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ORDER_NOT_SEARCH))
	}
	res := model.DB().Model(&model.CoreSqlOrder{}).
		Where("work_id =? AND `status` =? AND current_step=?", req.WorkId, model.OrderStatusAuditing, od.CurrentStep).
		Updates(map[string]interface{}{"status": model.OrderStatusRejected})
	if res.Error != nil || res.RowsAffected != 1 {
		return common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ORDER_NOT_SEARCH))
	}
	model.DB().Create(&model.CoreWorkflowDetail{
		WorkId:   req.WorkId,
		Username: user,
		Time:     time.Now().Format("2006-01-02 15:04"),
		Action:   i18n.DefaultLang.Load(i18n.ORDER_REJECT_MESSAGE),
	})
	model.DB().Create(&model.CoreOrderComment{
		WorkId:   req.WorkId,
		Username: user,
		Content:  fmt.Sprintf("驳回理由: %s", req.Text),
		Time:     time.Now().Format("2006-01-02 15:04"),
	})
	pusher.NewMessagePusher(req.WorkId).Order().OrderBuild(pusher.RejectStatus).Push()
	return common.SuccessPayLoadToMessage(i18n.DefaultLang.Load(i18n.ORDER_REJECT_STATE))
}

// delayKill 终止延迟工单：审核中(2)或等待执行(5)的延迟工单直接置为失败(4)。
// 正在执行(3)的工单不经这里置状态——OSC 由 KillOSC 发 SIGTERM 后经执行链路
// 的 FinalizeExecution 落到 4，普通引擎执行没有中断手段，保持原状态由收尾决定。
// 返回是否确实终止了工单（0 行命中说明状态不符，调用方不应再写流水/返回成功）。
func delayKill(workId string) (string, bool) {
	res := model.DB().Model(&model.CoreSqlOrder{}).
		Where("work_id =? AND `status` IN ?", workId, []int{model.OrderStatusAuditing, model.OrderStatusWaiting}).Where("batch_id = '' OR status = ?", model.OrderStatusWaiting).
		Updates(map[string]interface{}{"status": model.OrderStatusFailed, "execute_time": time.Now().Format("2006-01-02 15:04")})
	if res.Error != nil || res.RowsAffected != 1 {
		return "", false
	}
	return i18n.DefaultLang.Load(i18n.ORDER_DELAY_KILL_DETAIL), true
}

// hasOrderPermission 判断用户是否有权操作该工单
func hasOrderPermission(workId, user string) bool {
	if !common.IsOrderRelated(workId, user) {
		return false
	}
	var o model.CoreSqlOrder
	var s model.CoreDataSource
	if workOrderDB().Select("source_id").Where("work_id = ?", workId).Take(&o).Error != nil || workOrderDB().Where("source_id = ?", o.SourceId).Take(&s).Error != nil {
		return false
	}
	p := permission.NewPermissionService(workOrderDB())
	if model.TestChangeExempt(&s) {
		return p.HasRole(user, permission.Developer)
	}
	return p.HasRole(user, permission.SystemAdmin)
}

func CanExecuteOrder(workID, user string) bool {
	if systemActor(user) || !hasOrderPermission(workID, user) {
		return false
	}
	var order model.CoreSqlOrder
	if err := workOrderDB().Where("work_id = ?", workID).First(&order).Error; err != nil {
		return false
	}
	var source model.CoreDataSource
	if workOrderDB().Where("source_id = ?", order.SourceId).Take(&source).Error != nil || validateBoundSource(workOrderDB(), &order, &source, user) != nil {
		return false
	}
	if model.ProtectedSource(&source) {
		return true
	}
	return permission.NewPermissionService(workOrderDB()).Equal(&permission.Control{User: user, Kind: order.Type, SourceId: order.SourceId})
}

// isNotIdempotent 校验当前用户是请求层级(req.Flag)的审批人，并返回下一层审批人与
// 是否末级。注意：这里只做「人是否对」的校验，「工单状态/层级是否还能被推进」由
// MultiAuditOrder 的 UPDATE 守卫（status=2 AND current_step=flag）兜底。
func isNotIdempotent(r *Confirm, user string) ([]string, bool, bool) {
	if r.Flag < 0 {
		return nil, false, false
	}
	tpl := r.GetTPL()
	if len(tpl) > r.Flag {
		if !isAuditor(tpl[r.Flag].Auditor, user) {
			return nil, false, false
		}
		if r.Flag+1 == len(tpl) {
			return tpl[r.Flag].Auditor, true, true
		}
		return tpl[r.Flag+1].Auditor, false, true
	}
	return nil, false, false
}
