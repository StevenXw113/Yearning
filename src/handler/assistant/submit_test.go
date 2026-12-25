package assistant

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"Yearning-go/src/handler/common"
	"github.com/cookieY/yee"
)

func TestSubmitDraftRejectsLegacyExampleBeforeOrderCreation(t *testing.T) {
	app := yee.New()
	app.POST("/submit", SubmitDraft)
	req := httptest.NewRequest(http.MethodPost, "/submit", strings.NewReader(`{"needs_dba_input":true}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	var result struct {
		Code int
		Text string
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || result.Code == 1200 || result.Text != common.ExampleSubmissionDisabled {
		t.Fatalf("expected legacy example rejection, got %s", rec.Body.String())
	}
}
