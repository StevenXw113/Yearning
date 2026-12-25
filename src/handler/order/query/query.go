package query

import (
	"Yearning-go/src/handler/common"
	"Yearning-go/src/handler/order/audit"
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/lib/permission"
	"Yearning-go/src/lib/pusher"
	"Yearning-go/src/model"
	"github.com/cookieY/yee"
	"github.com/golang-jwt/jwt/v5"
	"gorm.io/gorm"
	"net/http"
	"time"
)

func queryListScope(mine, isRecord bool, user string) func(*gorm.DB) *gorm.DB {
	if mine || !isRecord {
		return common.AccordingToUsernameEqual(user)
	}
	return func(db *gorm.DB) *gorm.DB { return db }
}

func FetchQueryOrder(c yee.Context) (err error) {
	mine := c.QueryParam("tp") == "mine"
	common.WsPageList(c, true, func(user string, _ jwt.MapClaims, u *common.PageList[[]model.CoreQueryOrder]) {
		isRecord := permission.NewPermissionService(model.DB()).CanViewRecords(user)
		scope := queryListScope(mine, isRecord, user)
		u.Paging().OrderBy("(status = 2) DESC, date DESC").Query(
			// 非管理员只能查看自己的申请。
			scope,
			common.AccordingToUsername(u.Expr.Username),
			common.AccordingToRealName(u.Expr.RealName),
			common.AccordingToDate(u.Expr.Picker),
			common.AccordingToWorkId(u.Expr.WorkId),
			common.AccordingToAllQueryOrderState(u.Expr.Status),
		)
	})
	return nil
}
func FetchQueryRecordProfile(c yee.Context) (err error) {
	u := new(audit.Confirm)
	if err = c.Bind(u); err != nil {
		return
	}
	// 查询明细含用户执行过的全部 SQL，仅工单归属人和系统管理员可查看
	token := new(factory.Token).JwtParse(c)
	var order model.CoreQueryOrder
	if err := model.DB().Model(model.CoreQueryOrder{}).Select("username").Where("work_id =?", u.WorkId).First(&order).Error; err != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_FAKE)))
	}
	if order.Username != token.Username && !permission.NewPermissionService(model.DB()).CanViewRecords(token.Username) {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_ORDER_NOT_RELATED)))
	}
	start, end := factory.Paging(u.Page, 15)
	var (
		page int64
		data []model.CoreQueryRecord
	)
	model.DB().Model(&model.CoreQueryRecord{}).Where("work_id =?", u.WorkId).Count(&page).Offset(start).Limit(end).Find(&data)
	return c.JSON(http.StatusOK, common.SuccessPayload(map[string]interface{}{"data": data, "page": page}))
}

func QueryDeleteEmptyRecord(c yee.Context) (err error) {
	user := new(factory.Token).JwtParse(c).Username
	if user == "" {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_FAKE)))
	}
	// Keep ownership and the no-records condition in the same deletion statement.
	result := model.DB().Where("username = ? AND status = ?", user, 3).
		Where("NOT EXISTS (SELECT 1 FROM core_query_records WHERE core_query_records.work_id = core_query_orders.work_id)").
		Delete(&model.CoreQueryOrder{})
	if result.Error != nil {
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_FAKE)))
	}
	return c.JSON(http.StatusOK, common.SuccessPayLoadToMessage(i18n.DefaultLang.Load(i18n.INFO_ORDER_IS_CLEAR)))
}

func QueryHandlerSets(c yee.Context) (err error) {
	u := new(common.QueryOrder)
	if err = c.Bind(u); err != nil {
		c.Logger().Error(err.Error())
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_BIND)))
	}
	token := new(factory.Token).JwtParse(c)
	switch c.Params("tp") {
	case "agreed":
		if updateQueryApproval(u.WorkId, token.Username, 2) {
			pusher.NewMessagePusher(u.WorkId).Query().QueryBuild(pusher.AgreeStatus).Push()
			return c.JSON(http.StatusOK, common.SuccessPayLoadToMessage(i18n.DefaultLang.Load(i18n.INFO_ORDER_IS_AGREE)))
		}
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_FAKE)))
	case "reject":
		if updateQueryApproval(u.WorkId, token.Username, 4) {
			pusher.NewMessagePusher(u.WorkId).Query().QueryBuild(pusher.RejectStatus).Push()
			return c.JSON(http.StatusOK, common.SuccessPayLoadToMessage(i18n.DefaultLang.Load(i18n.INFO_ORDER_IS_REJECT)))
		}
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_FAKE)))
	case "undo":
		t := new(factory.Token)
		t.JwtParse(c)
		var order model.CoreQueryOrder
		model.DB().Model(model.CoreQueryOrder{}).Select("work_id").Where("username =? AND status = 2", t.Username).Last(&order)
		model.DB().Model(model.CoreQueryOrder{}).Where("work_id =?", order.WorkId).Updates(&model.CoreSqlOrder{Status: 3})
		return c.JSON(http.StatusOK, common.SuccessPayLoadToMessage(i18n.DefaultLang.Load(i18n.INFO_ORDER_IS_END)))
	case "stop":
		q := model.DB().Model(&model.CoreQueryOrder{}).Where("work_id = ? AND status = 2", u.WorkId)
		if !permission.IsSuperUser(token.Username) {
			q = q.Where("username = ?", token.Username)
		}
		if res := q.Update("status", 3); res.Error != nil || res.RowsAffected != 1 {
			return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_FAKE)))
		}
		return c.JSON(http.StatusOK, common.SuccessPayLoadToMessage(i18n.DefaultLang.Load(i18n.INFO_ORDER_IS_END)))
	case "cancel":
		// 必须限定到当前用户，否则会把全表查询工单置为结束
		model.DB().Model(model.CoreQueryOrder{}).Where("username =?", token.Username).Updates(&model.CoreQueryOrder{Status: 3})
		return c.JSON(http.StatusOK, common.SuccessPayLoadToMessage(i18n.DefaultLang.Load(i18n.INFO_ORDER_IS_ALL_END)))
	default:
		return
	}
}

// updateQueryApproval atomically checks the reviewer and pending state, so a
// repeated request or concurrent approval/rejection cannot overwrite a decision.
func updateQueryApproval(workID, user string, status int) bool {
	if workID == "" || user == "" || (status != 2 && status != 4) {
		return false
	}
	updates := map[string]any{"status": status}
	if status == 2 {
		updates["approval_time"] = time.Now().Format("2006-01-02 15:04")
	}
	q := model.DB().Model(&model.CoreQueryOrder{}).Where("username <> ?", user)
	if !permission.IsSuperUser(user) {
		return false
	}
	updates["assigned"] = user
	q = q.Where("work_id = ? AND status = ?", workID, 1)
	result := q.Updates(updates)
	return result.Error == nil && result.RowsAffected == 1
}

func AuditQueryOrderProfileFetchApis(c yee.Context) (err error) {
	switch c.Params("tp") {
	case "profile":
		return FetchQueryRecordProfile(c)
	default:
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_FAKE)))
	}
}

func AuditQueryOrderApis(c yee.Context) (err error) {
	return FetchQueryOrder(c)
}
