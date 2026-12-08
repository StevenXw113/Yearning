package assistant

import (
	"net/http"

	"Yearning-go/src/handler/assistantadmin"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/lib/permission"
	"Yearning-go/src/model"
	"github.com/cookieY/yee"
)

// LegacyUnavailable closes the old unfiltered chat/advisor routes, including
// direct API calls that bypass the new UI and shared privacy/budget controls.
func LegacyUnavailable(c yee.Context) error {
	return c.JSON(http.StatusOK, map[string]any{"code": 6001, "text": "旧 AI 接口已迁移，请使用数据库 AI 助手 /assistant", "payload": map[string]string{"path": "/assistant"}})
}

func Register(e *yee.Core) {
	r := e.Group("/api/v4/ai-assistant", factory.JwtMiddleware(model.JwtSigningKey()))
	r.GET("/sources", Sources)
	r.GET("/metadata", Metadata)
	r.GET("/sessions", ListSessions)
	r.POST("/sessions", CreateSession)
	r.GET("/sessions/:session_id", GetSession)
	r.DELETE("/sessions/:session_id", DeleteSession)
	r.POST("/sessions/:session_id/clear", ClearSession)
	r.POST("/sessions/:session_id/stop", Stop)
	r.POST("/sessions/:session_id/messages", SendMessage)
	r.GET("/sessions/:session_id/drafts/:draft_id", GetDraft)
	r.POST("/sessions/:session_id/drafts/:draft_id/revisions", ReviseDraft)
	r.POST("/sessions/:session_id/drafts/:draft_id/submit", SubmitDraft)
	admin := r.Group("/admin", func(c yee.Context) error {
		if !permission.IsSuperUser(username(c)) {
			return c.ServerError(http.StatusForbidden, "没有管理权限")
		}
		return nil
	})
	admin.GET("/providers", assistantadmin.ListProviders)
	admin.POST("/providers", assistantadmin.SaveProvider)
	admin.DELETE("/providers/:provider_id", assistantadmin.DeleteProvider)
	admin.GET("/budget", assistantadmin.GetBudget)
	admin.POST("/budget", assistantadmin.SaveBudget)
	admin.POST("/budget/assess", assistantadmin.AssessBudget)
	admin.POST("/budget/reconcile", assistantadmin.ReconcileUsage)
}
