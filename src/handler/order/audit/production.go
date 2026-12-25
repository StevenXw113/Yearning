package audit

import (
	"Yearning-go/src/handler/common"
	"Yearning-go/src/handler/manage/flow"
	"Yearning-go/src/lib/localadmin"
	"Yearning-go/src/lib/permission"
	"Yearning-go/src/lib/sso"
	"Yearning-go/src/model"
	"Yearning-go/src/scheduler"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"slices"
	"strings"
	"time"
)

// Legacy automatic requests must never be dispatched as a human operator.
func systemActor(name string) bool {
	return name == "Production Workflow" || name == "DelayScheduler" || name == "AutoTask Robot"
}

// Revalidate current approval membership and any template allowlist.
func productionReviewer(db *gorm.DB, s *model.CoreDataSource, user string) bool {
	steps, _, err := flow.ResolveSteps(db, s, "")
	return err == nil && len(steps) == 2 && slices.Contains(steps[1].Auditor, user)
}
func approvedDigest(o *model.CoreSqlOrder) string {
	b, _ := json.Marshal([]any{scheduler.Fingerprint(o), o.SourceRevision, o.WorkId, o.Username, o.Backup, o.ApprovedUntil, o.ProductionApprover, o.SQLPreparedBy, o.Table, string(o.ReviewRules), o.Text, o.BatchId, o.Delay})
	return fmt.Sprintf("%x", sha256.Sum256(b))
}
func productionEvidence(o *model.CoreSqlOrder, actor string, now int64) bool {
	return o != nil && actor != "" && !systemActor(actor) && actor != o.Username && actor != o.SQLPreparedBy && actor != o.ProductionApprover && o.ProductionApprover != "" && o.ProductionApprover != o.Username && o.ProductionApprover != o.SQLPreparedBy && o.ApprovedUntil > now && o.ApprovedDigest == approvedDigest(o)
}
func validateBoundSource(db *gorm.DB, o *model.CoreSqlOrder, s *model.CoreDataSource, actor string) error {
	if o == nil || s == nil || model.ConflictingTestSource(s) || o.SourceRevision != "" && o.SourceRevision != model.SourceRevision(s) {
		return errors.New("数据源或连接目标已变化，请重新提单")
	}
	if model.TestChangeExempt(s) != o.TestExempt || o.TestExempt && (o.SourceRevision == "" || o.Username != actor) {
		return errors.New("免审工单的目标或提交人已变化")
	}
	if !model.ProtectedSource(s) {
		if o.ProductionApprover != "" {
			return errors.New("原生产工单不可切换环境执行")
		}
		return nil
	}
	if s.IsQuery == 1 || o.TestExempt || o.SourceRevision == "" || !productionEvidence(o, actor, time.Now().Unix()) {
		return errors.New("生产审批已失效、已过期或执行人与提交、审批人冲突")
	}
	p := permission.NewPermissionService(db)
	if !p.CanSubmitProduction(o.Username, s) || !productionReviewer(db, s, o.ProductionApprover) {
		return errors.New("生产工单的提单或审批授权已失效")
	}
	if o.Delay != "manual" || !isAuditor(strings.Split(o.Assigned, ","), actor) || !p.HasRole(actor, permission.SystemAdmin) {
		return errors.New("仅允许工单已分配的系统管理员执行")
	}
	return nil
}

// Only dispatch needs online evidence: listing, scheduling and cancelling must not depend on others being logged in.
func verifyProductionSessions(parent context.Context, o *model.CoreSqlOrder, actor string) error {
	ctx, cancel := context.WithTimeout(parent, 6*time.Second)
	defer cancel()
	for _, name := range []string{o.Username, o.ProductionApprover, actor} {
		if name == model.LocalAdminUsername {
			if !localadmin.Active() {
				return errors.New("常驻本地管理员会话失效，未执行")
			}
			continue
		}
		if sso.VerifySubject(ctx, name) != nil {
			return errors.New("无法核验生产工单参与人的统一登录状态，未执行；请重新登录后再执行")
		}
	}
	return nil
}

func approveProduction(o *model.CoreSqlOrder, s *model.CoreDataSource, user string, step int) common.Resp {
	p := permission.NewPermissionService(workOrderDB())
	if step != 1 || !CanReviewProduction(o, s, user) || o.TestExempt || o.NeedsDBAInput || o.RequiresDBAApproval || !p.CanSubmitProduction(o.Username, s) {
		return common.ERR_COMMON_TEXT_MESSAGE("当前版本、生产提单或审批资格无效，请重新提单")
	}
	executors, err := p.Candidates(permission.SystemAdmin)
	if err != nil {
		return common.ERR_COMMON_MESSAGE(err)
	}
	executors = slices.DeleteFunc(executors, func(u string) bool {
		return u == user || u == o.Username || u == o.SQLPreparedBy || systemActor(u) || strings.Contains(u, ",")
	})
	if len(executors) == 0 {
		return common.ERR_COMMON_TEXT_MESSAGE("没有符合职责分离要求的执行管理员")
	}
	now := time.Now()
	o.ProductionApprover = user
	o.ApprovedUntil = now.Add(24 * time.Hour).Unix()
	message := "审批通过，等待系统管理员选择立即执行或定时执行"
	err = workOrderDB().Transaction(func(tx *gorm.DB) error {
		updates := map[string]any{"status": model.OrderStatusWaiting, "production_approver": user, "approved_digest": approvedDigest(o), "approved_until": o.ApprovedUntil, "assigned": strings.Join(executors, ",")}
		if len(o.ExecutionAuthorization) > 0 {
			updates["execution_authorization"] = o.ExecutionAuthorization
		}
		result := tx.Model(&model.CoreSqlOrder{}).Where("work_id = ? AND status = ? AND current_step = ? AND sql_revision = ? AND source_revision = ? AND `sql` = ? AND `delay` = ? AND assigned = ? AND queue_state = ''", o.WorkId, model.OrderStatusAuditing, step, o.SQLRevision, o.SourceRevision, o.SQL, o.Delay, o.Assigned).Updates(updates)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return errors.New("审批状态已变化，请刷新")
		}
		return tx.Create(&model.CoreWorkflowDetail{WorkId: o.WorkId, Username: user, Time: now.Format("2006-01-02 15:04"), Action: message + "，执行窗口至 " + time.Unix(o.ApprovedUntil, 0).Format("2006-01-02 15:04:05")}).Error
	})
	if err != nil {
		return common.ERR_COMMON_MESSAGE(err)
	}
	return common.SuccessPayLoadToMessage(message)
}

// UI hint only: admission and final dispatch independently revalidate the order.
func CanOperateOrder(o *model.CoreSqlOrder, user string) bool {
	if o == nil || !common.IsOrderRelated(o.WorkId, user) {
		return false
	}
	var src model.CoreDataSource
	if err := workOrderDB().Where("source_id = ?", o.SourceId).Take(&src).Error; err != nil {
		return false
	}
	if model.ProtectedSource(&src) {
		return validateBoundSource(workOrderDB(), o, &src, user) == nil
	}
	return o.ProductionApprover == "" && (!o.TestExempt || o.Username == user) && hasOrderPermission(o.WorkId, user)
}

func CanReviewProduction(o *model.CoreSqlOrder, s *model.CoreDataSource, user string) bool {
	if o == nil || s == nil || o.Delay != "manual" || o.Status != model.OrderStatusAuditing || o.CurrentStep != 1 || o.SourceId != s.SourceId || !model.ProtectedSource(s) || o.SourceRevision != model.SourceRevision(s) || o.Username == user || o.SQLPreparedBy == user || !isAuditor(strings.Split(o.Assigned, ","), user) {
		return false
	}
	return productionReviewer(workOrderDB(), s, user)
}
