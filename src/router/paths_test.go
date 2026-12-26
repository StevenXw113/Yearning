package router

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/cookieY/yee"
)

func TestBusinessPathsRequireAuthAndHaveNoVersionAliases(t *testing.T) {
	app := yee.New()
	AddRouter(app)
	for _, route := range []struct {
		method, path string
		websocket    bool
	}{
		{http.MethodGet, "/access", false},
		{http.MethodGet, "/fetch/source", false},
		{http.MethodPut, "/manage/db", false},
		{http.MethodGet, "/manage/rule-catalog", false},
		{http.MethodGet, "/manage/rule-sets", false},
		{http.MethodPut, "/manage/rule-sets", false},
		{http.MethodPost, "/manage/rule-sets", false},
		{http.MethodDelete, "/manage/rule-sets", false},
		{http.MethodGet, "/manage/text-rules", false},
		{http.MethodGet, "/query/results", true},
		{http.MethodGet, "/audit/query/list", true},
		{http.MethodGet, "/record/list", true},
		{http.MethodGet, "/ai-assistant/sources", false},
		{http.MethodPost, "/ai-assistant/sessions/test/messages", false},
		{http.MethodGet, "/ai-assistant/admin/providers", false},
	} {
		check := func(path string, want int) {
			t.Helper()
			req := httptest.NewRequest(route.method, path, nil)
			if route.websocket {
				req.Header.Set("Connection", "Upgrade")
				req.Header.Set("Upgrade", "websocket")
				req.Header.Set("Sec-WebSocket-Protocol", "invalid")
			} else {
				req.Header.Set("Authorization", "Bearer invalid")
			}
			rec := httptest.NewRecorder()
			app.ServeHTTP(rec, req)
			if rec.Code != want {
				t.Errorf("%s %s: got %d, want %d", route.method, path, rec.Code, want)
			}
		}
		check("/api"+route.path, http.StatusUnauthorized)
		for _, version := range []string{"v1", "v2", "v3", "v4", "v10"} {
			check("/api/"+version+route.path, http.StatusNotFound)
		}
	}
}

func TestRetiredRuleRoutesAreAbsent(t *testing.T) {
	app := yee.New()
	AddRouter(app)
	for _, path := range []string{"roles/list", "roles/global", "roles/global_updated", "roles/add", "roles/updated", "roles/custom_list", "rules-manifest"} {
		for _, method := range []string{"GET", "POST"} {
			rec := httptest.NewRecorder()
			app.ServeHTTP(rec, httptest.NewRequest(method, "/api/manage/"+path, nil))
			if rec.Code != http.StatusNotFound {
				t.Errorf("legacy %s %s reachable: %d", method, path, rec.Code)
			}
		}
	}
}
