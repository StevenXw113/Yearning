package record

import (
	"Yearning-go/src/handler/common"
	"Yearning-go/src/lib/permission"
	"Yearning-go/src/model"
	"fmt"
	"github.com/cookieY/yee"
	"github.com/golang-jwt/jwt/v5"
	"net/http"
	"time"
)

type groupBy struct {
	C    int    `json:"count"`
	Time string `json:"time"`
	Type string `json:"type"`
}

func timeAdd(add string) string {
	m, _ := time.ParseDuration(fmt.Sprintf("%sh", add))
	return time.Now().Add(m).Format("2006-01-02")
}

func RecordDashAxis(c yee.Context) (err error) {
	var order []groupBy
	model.DB().Model(model.CoreSqlOrder{}).Select("substring(date,1,10) as `time`, count(*) as c,type").Where("date > ?", timeAdd("-2160")).Group("substring(date,1,10) ,`type`").Scan(&order)
	return c.JSON(http.StatusOK, common.SuccessPayload(order))
}

func RecordOrderList(c yee.Context) (err error) {
	// 每次分页重新检查权限，已有连接也不能保留被撤销的审计权限。
	common.WsPageList(c, true, func(user string, _ jwt.MapClaims, u *common.PageList[[]model.CoreSqlOrder]) {
		if !permission.NewPermissionService(model.DB()).CanViewRecords(user) {
			u.Data, u.Page = nil, 0
			return
		}
		common.GroupedOrderPage(u, common.QueryField,
			common.AccordingToAllOrderType(u.Expr.Type),
			common.AccordingToAllOrderState(u.Expr.Status),
			common.AccordingToDate(u.Expr.Picker),
			common.AccordingToText(u.Expr.Text),
		)
	})
	return nil
}
