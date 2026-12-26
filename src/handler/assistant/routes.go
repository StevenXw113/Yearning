package assistant

import (
	"net/http"

	"Yearning-go/src/handler/assistantadmin"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/lib/permission"
	"Yearning-go/src/model"
	"github.com/cookieY/yee"
)

func Register(e *yee.Core) {
	r := e.Group("/api/ai-assistant", factory.JwtMiddleware(model.JwtSigningKey()))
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
