package flow

import (
	"Yearning-go/src/handler/common"
	"Yearning-go/src/i18n"
	"Yearning-go/src/model"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cookieY/yee"
	yeelogger "github.com/cookieY/yee/logger"
	"gorm.io/gorm"
)

// Exercise the real handlers only inside the isolated loopback fixture, never
// delete records by display name from a configured application database.
func checkTemplateAPI(t *testing.T, db *gorm.DB, id uint) {
	t.Helper()
	oldDB, oldLogger := model.DB(), model.DefaultLogger
	model.UseDB(db)
	model.DefaultLogger = yeelogger.DefaultLogger
	defer func() { model.UseDB(oldDB); model.DefaultLogger = oldLogger }()
	i18n.MakeBuild(i18n.CN)
	app := yee.New()
	app.Restful("/tpl", TplRestApis())
	call := func(method, path, body string) common.Resp {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		var result common.Resp
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &result) != nil {
			t.Fatalf("bad template response: %d", rec.Code)
		}
		return result
	}
	list := call("GET", "/tpl?tp=flow", "")
	rows, ok := list.Payload.([]any)
	if list.Code != 1200 || !ok || len(rows) != 4 {
		t.Fatal("missing templates")
	}
	var found bool
	for _, r := range rows {
		row := r.(map[string]any)
		if row["id"] == float64(id) {
			found = row["production_bound"] == true && row["bindings"] == float64(1)
		}
	}
	if !found {
		t.Fatal("production reference missing")
	}
	if got := call("PUT", "/tpl", fmt.Sprintf(`{"id":%d}`, id)); got.Code != 1200 || got.Payload.(map[string]any)["steps"] == nil {
		t.Fatal("could not open template")
	}
	for _, typ := range []int{2, 1} {
		body := fmt.Sprintf(`{"source":"api fixture","steps":[{"desc":"submit"},{"desc":"end","type":%d,"auditor":["admin"]}]}`, typ)
		if got := call("POST", "/tpl", body); (got.Code == 1200) != (typ == 1) {
			t.Fatalf("unexpected result for terminal node %d: %d", typ, got.Code)
		}
	}
	var created model.CoreWorkflowTpl
	if err := db.Where("source=?", "api fixture").Take(&created).Error; err != nil {
		t.Fatal(err)
	}
	if got := call("DELETE", fmt.Sprintf("/tpl?id=%d", created.ID), ""); got.Code != 1200 {
		t.Fatal("failed to remove unbound custom workflow")
	}
}
