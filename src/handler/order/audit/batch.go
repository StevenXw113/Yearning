package audit

import (
	"Yearning-go/src/handler/common"
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/model"
	"fmt"
	"github.com/cookieY/yee"
	"gorm.io/gorm"
	"net/http"
)

type batchExecuteResult struct {
	WorkId   string `json:"work_id"`
	Source   string `json:"source"`
	DataBase string `json:"data_base"`
	Ok       bool   `json:"ok"`
	Msg      string `json:"msg"`
}

// BatchExecute records all approved execution intents atomically.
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
	if err := model.DB().Where("batch_id =?", u.BatchId).Order("id").Find(&orders).Error; err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
	}
	if len(orders) == 0 {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ORDER_NOT_SEARCH)))
	}
	// 权限先整批校验：避免执行到一半才发现某条无权操作
	for i := range orders {
		if !common.IsOrderRelated(orders[i].WorkId, user.Username) {
			return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_ORDER_NOT_RELATED)))
		}
	}
	after, err := executionTime(u.Delay)
	if err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
	}
	results, err := queueProject(orders, user.Username, after)
	if err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_MESSAGE(err))
	}
	return c.JSON(http.StatusOK, common.SuccessPayload(results))
}

func queueProject(items []model.CoreSqlOrder, actor, after string) ([]batchExecuteResult, error) {
	results := make([]batchExecuteResult, 0, len(items))
	var waiting []*model.CoreSqlOrder
	for i := range items {
		o := &items[i]
		result := batchExecuteResult{WorkId: o.WorkId, Source: o.Source, DataBase: o.DataBase, Ok: true, Msg: "已完成，跳过"}
		if o.Status != model.OrderStatusFinished {
			if o.Status != model.OrderStatusWaiting {
				result.Ok = false
				result.Msg = "工单未通过审批、执行中或已失败，未新增执行请求"
				return []batchExecuteResult{result}, nil
			}
			if after != "" && o.ProductionApprover == "" {
				return nil, fmt.Errorf("工单 %s 尚未进入生产系统管理员节点", o.WorkId)
			}
			if err := validateQueueRequest(o, actor, after); err != nil {
				return nil, fmt.Errorf("工单 %s：%w", o.WorkId, err)
			}
			result.Msg = "已排队"
			if after != "" {
				result.Msg = "已定时：" + after + "（服务器时间）"
			}
			if len(waiting) > 0 {
				result.Msg = "等待前序工单完成"
			}
			waiting = append(waiting, o)
		}
		results = append(results, result)
	}
	err := workOrderDB().Transaction(func(tx *gorm.DB) error {
		for i, o := range waiting {
			if i == 0 {
				if err := orders.EnqueueTx(tx, o, actor, 0, after, model.OrderStatusWaiting); err != nil {
					return err
				}
			} else if err := orders.SequenceTx(tx, o, actor, after); err != nil {
				return err
			}
		}
		return nil
	})
	return results, err
}
