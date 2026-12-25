// Copyright 2019 HenryYee.
//
// Licensed under the AGPL, Version 3.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//    https://www.gnu.org/licenses/agpl-3.0.en.html
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// See the License for the specific language governing permissions and
// limitations under the License.

package router

import (
	"Yearning-go/src/apis"
	"Yearning-go/src/handler/assistant"
	"Yearning-go/src/handler/login"
	"Yearning-go/src/handler/manage"
	autoTask2 "Yearning-go/src/handler/manage/autoTask"
	db2 "Yearning-go/src/handler/manage/db"
	"Yearning-go/src/handler/manage/flow"

	roles2 "Yearning-go/src/handler/manage/roles"
	"Yearning-go/src/handler/manage/settings"
	user2 "Yearning-go/src/handler/manage/user"
	audit2 "Yearning-go/src/handler/order/audit"
	query2 "Yearning-go/src/handler/order/query"
	"Yearning-go/src/handler/order/record"
	"Yearning-go/src/handler/personal"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/lib/permission"
	"Yearning-go/src/model"
	"net/http"

	"github.com/cookieY/yee"
	"github.com/golang-jwt/jwt/v5"
)

func SuperManageGroup() yee.HandlerFunc {
	return func(c yee.Context) (err error) {
		role := new(factory.Token).JwtParse(c)
		if permission.IsSuperUser(role.Username) {
			return
		}
		return c.ServerError(http.StatusForbidden, "非法越权操作！")
	}
}

func SuperRecorderGroup() yee.HandlerFunc {
	return func(c yee.Context) (err error) {
		// websocket 请求无法走 JWT 中间件注入的 claims，需自行解析 Sec-WebSocket-Protocol 上的令牌
		if c.IsWebsocket() {
			token, terr := factory.WsRequestToken(c.Request())
			if terr != nil || token == nil || !token.Valid {
				return c.ServerError(http.StatusForbidden, "Non-authorized operation！")
			}
			claims, ok := token.Claims.(jwt.MapClaims)
			if !ok {
				return c.ServerError(http.StatusForbidden, "Non-authorized operation！")
			}
			name, _ := claims["name"].(string)
			if permission.NewPermissionService(model.DB()).CanViewRecords(name) {
				return nil
			}
			return c.ServerError(http.StatusForbidden, "Non-authorized operation！")
		}
		role := new(factory.Token).JwtParse(c)
		if permission.NewPermissionService(model.DB()).CanViewRecords(role.Username) {
			return
		}
		return c.ServerError(http.StatusForbidden, "Non-authorized operation！")
	}
}

func AddRouter(e *yee.Core) {
	e.GET("/fetch", login.UserReqSwitch)
	e.GET("/lang", login.SystemLang)
	e.GET("/sso/state", login.SSOState)
	if model.C.LocalAdmin.Enable {
		e.POST("/sso/local/login", login.LocalLogin)
		e.POST("/sso/local/logout", login.LocalLogout)
	}
	if model.EnterpriseEnabled() {
		e.GET("/sso/login", login.SSOLogin)
		e.GET("/sso/callback", login.SSOCallback)
		e.POST("/sso/session", login.SSOSession)
		e.POST("/sso/logout", login.SSOLogout)
		if model.C.OIDC.Enable {
			e.POST("/sso/oidc-backchannel-logout", login.OIDCBackchannel)
			e.GET("/sso/end-session", login.OIDCEndSession)
			e.GET("/sso/signed-out", login.OIDCSignedOut)
		} else {
			e.POST("/sso/backchannel-logout", login.SSOBackchannel)
		}
	}
	// 探针与指标：JWT 之外（探针/Prometheus 不带用户令牌），仅暴露状态与聚合计数
	apis.RegisterProbeRoutes(e)
	// 校验 key 必须与 factory.JwtAuth 的签名 key 一致：两者都用派生自 SecretKey 的
	// JwtSigningKey()，否则登录签发的 token 会被判 signature is invalid，导致所有 /api/v2 请求 401。
	// 认证中间件是本仓自有实现(factory.JwtMiddleware):yee 内置版锁定 golang-jwt v3,
	// 是 v3 无法退役的唯一原因;本版语义与 yee 版逐条对齐,统一走 jwt/v5。
	MountBusinessAPI(e, factory.JwtMiddleware(model.JwtSigningKey()))
}

// MountBusinessAPI requires an authentication middleware. Production supplies paired session validation.
func MountBusinessAPI(e *yee.Core, authenticate yee.HandlerFunc) {
	if authenticate == nil {
		panic("authentication middleware is required")
	}
	r := e.Group("/api/v2", authenticate)
	if model.C.LocalAdmin.Enable {
		r.POST("/local-admin/password", login.ChangeLocalPassword)
	}
	r.POST("/chat", assistant.LegacyUnavailable)
	assistant.Register(e)
	r.Restful("/common/:tp", personal.PersonalRestFulAPis())
	r.Restful("/dash/:tp", apis.YearningDashApis())
	r.Restful("/fetch/:tp", apis.YearningFetchApis())
	r.Restful("/query/:tp", apis.YearningQueryApis())
	r.GET("/board/get", manage.GeneralGetBoard)

	audit := r.Group("/audit")
	audit.Restful("/order/:tp", audit2.AuditRestFulAPis())
	audit.Restful("/query/:tp", query2.AuditQueryRestFulAPis())

	re := r.Group("/record", SuperRecorderGroup())
	re.GET("/axis", record.RecordDashAxis)
	re.GET("/list", record.RecordOrderList)
	// 归档数据追溯（ArchiveDays 归档 cron 迁入 *_archive 表的数据）
	re.GET("/archive", record.ArchiveOrderList)
	re.GET("/archive_detail", record.ArchiveOrderDetail)

	r.GET("/access", user2.MyAccess)
	r.GET("/access/audit", user2.AuditSummary)
	manager := r.Group("/manage", SuperManageGroup())
	manager.GET("/bindings", user2.RoleSettings)
	manager.POST("/bindings", user2.UpdateRoleSettings)
	manager.POST("/board/post", manage.GeneralPostBoard)

	db := manager.Group("/db")
	db.Restful("", db2.ManageDbApi())

	manager.PUT("/members", user2.ListMembers)
	manager.GET("/members/principals", user2.Principals)
	manager.GET("/members/events", user2.RoleEvents)

	tpl := manager.Group("/tpl")
	tpl.Restful("", flow.TplRestApis())

	setting := manager.Group("/setting")
	setting.Restful("", settings.SettingsApis())
	setting.POST("/brand", settings.SuperSaveBrand)

	roles := manager.Group("/roles/:tp")
	roles.Restful("", roles2.RolesApis())
	manager.GET("/rules-manifest", roles2.SuperRulesManifest)
	manager.GET("/rule-sets/export", roles2.SuperRuleSetExport)
	manager.POST("/rule-sets/import", roles2.SuperRuleSetImport)

	autoTask := manager.Group("/task")
	autoTask.Restful("", autoTask2.SuperAutoTaskApis())
}
