package audit

import (
	"encoding/json"

	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"Yearning-go/src/handler/common"
	"Yearning-go/src/lib/dbengine"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/lib/permission"
	"Yearning-go/src/model"

	"github.com/cookieY/yee"
	"gorm.io/gorm"
)

type DBAApprovalRequest struct {
	SQLRevision *uint  `json:"sql_revision"`
	WorkId      string `json:"work_id"`
	Action      string `json:"action"`
	Reason      string `json:"reason"`
}

func DBAApprovalOrder(c yee.Context) error {
	req := new(DBAApprovalRequest)
	if err := c.Bind(req); err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("DBA 特批请求非法"))
	}
	user := new(factory.Token).JwtParse(c).Username
	if !permission.NewPermissionService(model.DB()).CanApproveDBA(user) {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("需要高危工单特批权限"))
	}
	action, err := normalizeDBAAction(req.Action)
	if err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(err.Error()))
	}
	if err := validateDBAApprovalInput(action, req.Reason); err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(err.Error()))
	}

	var order model.CoreSqlOrder
	err = model.DB().Model(model.CoreSqlOrder{}).
		Where("work_id =?", strings.TrimSpace(req.WorkId)).First(&order).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("工单不存在"))
	}
	if err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
	}
	if order.Status != model.OrderStatusAuditing && order.Status != model.OrderStatusWaiting && order.Status != model.OrderStatusFailed {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("仅审核中、待执行或失败工单可进行 DBA 特批"))
	}
	if order.NeedsDBAInput && !order.SQLReady {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("请先补充真实 SQL，再对当前版本进行 DBA 特批"))
	}
	if order.NeedsDBAInput && (req.SQLRevision == nil || *req.SQLRevision != order.SQLRevision) {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("SQL 修订版本已变化，请刷新并核对当前 SQL 后进行 DBA 特批"))
	}
	var target model.CoreDataSource
	if err := model.DB().Where("source_id = ?", order.SourceId).Take(&target).Error; err != nil || model.ProtectedSource(&target) || model.IsTestEnvironment(&target) || order.TestExempt {
		return c.JSON(200, common.ERR_COMMON_TEXT_MESSAGE("该环境不支持独立特批"))
	}
	if err := ensureOrderDBARequirement(&order); err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
	}
	if !order.RequiresDBAApproval {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("该工单不需要 DBA 特批"))
	}
	source := target
	if (order.RiskLevel > 0 || dbengine.For(source.DBType).Policy().ApprovalBinding) && strings.TrimSpace(user) == strings.TrimSpace(order.Username) {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("申请人不能审批自己的高危工单"))
	}
	if order.DBAApprovalStatus == "approved" || order.DBAApprovalStatus == "rejected" {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("该工单 DBA 特批已完成，不能重复操作"))
	}

	var snapshot model.JSON
	if (source.DBType == model.DBTypeHBase || order.TestExempt && dbengine.For(source.DBType).Policy().ApprovalBinding) && action == "approve" {
		approver := ""
		if order.TestExempt {
			approver = user
		} else if order.Status != model.OrderStatusAuditing {
			return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE("HBase 仅允许对审核中的工单特批"))
		}
		auth, err := reviewApproval(&order, &source, approver)
		if err != nil {
			return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
		}
		snapshot, err = json.Marshal(auth)
		if err != nil {
			return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
		}
	}
	now := time.Now().Format("2006-01-02 15:04:05")
	err = saveDBAApproval(model.DB(), &order, action, user, strings.TrimSpace(req.Reason), now, snapshot)
	if err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
	}
	if action == "approve" {
		return c.JSON(http.StatusOK, common.SuccessPayLoadToMessage("高危操作 DBA 特批已通过"))
	}
	return c.JSON(http.StatusOK, common.SuccessPayLoadToMessage("高危操作 DBA 特批已驳回"))
}

func saveDBAApproval(db *gorm.DB, order *model.CoreSqlOrder, action, user, reason, now string, snapshot model.JSON) error {
	return db.Transaction(func(tx *gorm.DB) error {
		updates := dbaApprovalUpdates(action, user, reason, now)
		if action == "approve" && len(snapshot) > 0 {
			updates["execution_authorization"] = snapshot
		}
		res := tx.Model(model.CoreSqlOrder{}).
			Where("work_id =? AND source_id =? AND `sql` =? AND `status` =? AND requires_dba_approval =? AND dba_approval_status IN ?", order.WorkId, order.SourceId, order.SQL, order.Status, true, []string{"none", "pending"}).
			Where("sql_revision = ?", order.SQLRevision).
			Updates(updates)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return errors.New("DBA 特批状态已变化，请刷新后重试")
		}
		if err := tx.Create(&model.CoreWorkflowDetail{
			WorkId: order.WorkId, Username: user, Time: now,
			Action: fmt.Sprintf("高危操作 DBA %s：%s", action, reason),
		}).Error; err != nil {
			return err
		}
		// Only newly submitted immediate orders carry an execution intent.
		if action == "approve" && order.TestExempt && order.BatchId == "" && order.Delay == "none" && order.Status == model.OrderStatusWaiting && order.QueueState == "" {
			return orders.EnqueueTx(tx, order, order.Username, 0, "", model.OrderStatusWaiting)
		}
		return nil
	})
}

func normalizeDBAAction(action string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "approve":
		return "approve", nil
	case "reject":
		return "reject", nil
	default:
		return "", errors.New("DBA 特批动作必须为 approve 或 reject")
	}
}

func validateDBAApprovalInput(action, reason string) error {
	if action != "approve" && action != "reject" {
		return errors.New("DBA 特批动作必须为 approve 或 reject")
	}
	if strings.TrimSpace(reason) == "" {
		return errors.New("DBA 特批理由不能为空")
	}
	return nil
}

func dbaApprovalUpdates(action, approver, reason, now string) map[string]interface{} {
	status := "approved"
	if action == "reject" {
		status = "rejected"
	}
	updates := map[string]interface{}{
		"dba_approval_status": status,
		"dba_approver":        approver,
		"dba_approval_reason": reason,
		"dba_approval_time":   now,
	}
	if action == "reject" {
		updates["status"] = model.OrderStatusRejected
	}
	return updates
}
