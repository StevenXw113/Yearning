package personal

import (
	"Yearning-go/src/handler/common"
	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/permission"

	"Yearning-go/src/model"
	"github.com/cookieY/yee"
	"github.com/golang-jwt/jwt/v5"
	"net/http"
)

func PersonalFetchMyOrder(c yee.Context) (err error) {
	// 项目级工单按项目聚合分页（同批子工单不跨页），见 common.GroupedOrderPage
	common.WsPageList(c, true, func(user string, _ jwt.MapClaims, u *common.PageList[[]model.CoreSqlOrder]) {
		common.GroupedOrderPage(u, common.QueryField,
			common.AccordingToAllOrderType(u.Expr.Type),
			common.AccordingToAllOrderState(u.Expr.Status),
			common.AccordingToUsernameEqual(user),
			common.AccordingToDate(u.Expr.Picker),
			common.AccordingToText(u.Expr.Text),
			common.AccordingToWorkId(u.Expr.WorkId),
			common.AccordingToSource(u.Expr.Source),
		)
		common.MarkExecutionControls(u.Data, user, permission.NewPermissionService(model.DB()).Roles(user))
	})
	return nil
}
func GET(c yee.Context) (err error) {
	switch c.Params("tp") {
	case "list":
		return PersonalFetchMyOrder(c)
	case "batch":
		// 项目级工单批次查询：/common/batch?batch_id=xxx
		return BatchOrders(c)
	default:
		return c.JSON(http.StatusOK, common.ERR_COMMON_TEXT_MESSAGE(i18n.DefaultLang.Load(i18n.ER_REQ_FAKE)))
	}
}
