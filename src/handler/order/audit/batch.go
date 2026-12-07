package audit

import (
	"Yearning-go/src/handler/common"
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/model"
	"github.com/cookieY/yee"
	"net/http"
)

type batchExecuteResult struct {
	WorkId   string `json:"work_id"`
	Source   string `json:"source"`
	DataBase string `json:"data_base"`
	Ok       bool   `json:"ok"`
	Msg      string `json:"msg"`
}

// BatchExecute 项目级工单批量执行：按提交顺序串行执行批次内所有
// 已审批通过、等待执行(status=5)的子工单；任一失败即停止（后续 SQL 可能依赖前面的变更）。
// 每条子工单执行前先原子抢占(5→3)，并发触发的批次/人工执行不会重复落库。
func BatchExecute(c yee.Context) (err error) {
	u := new(Confirm)
	user := new(factory.Token).JwtParse(c)
	if err = c.Bind(u); err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_BIND)))
	}
	if u.BatchId == "" {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_FAKE)))
	}
	var orders []model.CoreSqlOrder
	model.DB().Where("batch_id =?", u.BatchId).Order("id").Find(&orders)
	if len(orders) == 0 {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ORDER_NOT_SEARCH)))
	}
	// 权限先整批校验：避免执行到一半才发现某条无权操作
	for i := range orders {
		if !common.IsOrderRelated(orders[i].WorkId, user.Username) {
			return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_ORDER_NOT_RELATED)))
		}
	}
	results := make([]batchExecuteResult, 0, len(orders))
	for i := range orders {
		o := &orders[i]
		r := batchExecuteResult{WorkId: o.WorkId, Source: o.Source, DataBase: o.DataBase, Ok: true}
		// 每条执行前重新读取，避免并发批次用旧快照越过失败或仍在执行的前序工单。
		if err := model.DB().Where("work_id =?", o.WorkId).First(o).Error; err != nil {
			r.Ok = false
			r.Msg = "读取工单状态失败，请刷新后重试"
			results = append(results, r)
			break
		}
		if err := checkPreparedSQL(o); err != nil {
			r.Ok = false
			r.Msg = "批次已停止：" + err.Error()
			results = append(results, r)
			break
		}
		if o.Status == model.OrderStatusFailed || o.Status == model.OrderStatusExecuting {
			r.Ok = false
			r.Msg = "批次已停止：该工单执行失败或仍在执行，请处理后再继续"
			results = append(results, r)
			break
		}
		if o.Status != 5 {
			r.Msg = "已跳过（未到执行阶段或已终结）"
			results = append(results, r)
			continue
		}
		if err := ensureOrderDBARequirement(o); err != nil {
			r.Ok = false
			r.Msg = err.Error()
			results = append(results, r)
			break
		}
		if !dbaApprovalSatisfied(o) {
			r.Ok = false
			r.Msg = "批次已停止：高危操作尚未完成 DBA 特批"
			results = append(results, r)
			break
		}
		// 抢占失败时停止，不能在前序工单结果未知时执行后续依赖。
		if !claimExecution(o, model.OrderStatusWaiting) {
			r.Msg = "已跳过（并发执行或状态已变化）"
			results = append(results, r)
			break
		}
		oscAsync, err := ExecuteWorkOrder(o, user.Username)
		if err != nil {
			FinalizeExecution(o.WorkId, err)
			r.Ok = false
			r.Msg = err.Error()
			results = append(results, r)
			// 失败即停：版本迭代的 SQL 往往存在前后依赖
			break
		}
		if !oscAsync {
			FinalizeExecution(o.WorkId, nil)
		} else {
			// OSC 在后台跑，等其完成后再触发批次，避免后续明细先于变更完成。
			r.Msg = "gh-ost 已在后台启动，进度见该工单详情「执行进度」页签；完成后可继续执行批次"
			results = append(results, r)
			break
		}
		results = append(results, r)
	}
	return c.JSON(http.StatusOK, common.SuccessPayload(results))
}
