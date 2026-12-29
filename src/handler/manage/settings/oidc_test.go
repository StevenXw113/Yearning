package settings

import (
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"Yearning-go/src/i18n"
	"Yearning-go/src/model"
	"github.com/cookieY/yee"
	yeelogger "github.com/cookieY/yee/logger"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestProviderAdminAPI(t *testing.T) {
	i18n.MakeBuild(i18n.CN)
	old, previousDB, previousLogger := model.C, model.DB(), model.DefaultLogger
	t.Cleanup(func() { model.C = old; model.UseDB(previousDB); model.DefaultLogger = previousLogger })
	model.DefaultLogger = yeelogger.DefaultLogger
	model.C = model.Config{}
	model.C.LocalAdmin.Enable = true
	model.C.LocalAdmin.Origin = "https://web.invalid"
	t.Setenv("OIDC_ENABLE", "")
	t.Setenv("OIDC_ISSUER", "https://id.invalid")
	t.Setenv("OIDC_CLIENT_SECRET", "fixture-only")
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: new(sql.DB), SkipInitializeWithVersion: true}), &gorm.Config{DisableAutomaticPing: true, SkipDefaultTransaction: true, DryRun: true, Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	model.UseDB(db)
	var stored model.JSON
	writes := 0
	if err := db.Callback().Query().Replace("gorm:query", func(tx *gorm.DB) {
		*tx.Statement.Dest.(*model.CoreGlobalConfiguration) = model.CoreGlobalConfiguration{ID: 7, OIDCProvider: stored}
		tx.RowsAffected = 1
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Update().Replace("gorm:update", func(tx *gorm.DB) {
		values := tx.Statement.Dest.(map[string]any)
		if len(values) != 1 || values["oidc_provider"] == nil {
			t.Fatal("unexpected settings write")
		}
		stored = values["oidc_provider"].(model.JSON)
		writes++
		tx.RowsAffected = 1
	}); err != nil {
		t.Fatal(err)
	}
	e := yee.New()
	e.GET("/oidc", SuperFetchOIDC)
	e.POST("/oidc", SuperSaveOIDC)
	request := func(method, body, contentType string, success bool) providerView {
		t.Helper()
		req := httptest.NewRequest(method, "/oidc", strings.NewReader(body))
		req.Header.Set("Content-Type", contentType)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		var response struct {
			Code    int          `json:"code"`
			Payload providerView `json:"payload"`
		}
		if rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(rec.Body.Bytes(), &response) != nil || (response.Code == 1200) != success || strings.Contains(rec.Body.String(), "fixture-only") {
			t.Fatalf("unexpected response: %d, code %d", rec.Code, response.Code)
		}
		return response.Payload
	}
	const valid = `{"enable":true,"auto_login":true,"issuer":"https://id.invalid","client_id":" app ","redirect_uri":"https://web.invalid/sso/callback"}`
	const ct = "application/json; charset=utf-8"
	initial := request("GET", "", "", true)
	if initial.Active || initial.Settings.AutoLogin || initial.Pending || !initial.SecretConfigured || initial.Settings.RedirectURI != "https://web.invalid/sso/callback" {
		t.Fatal("incorrect default state")
	}
	for _, extra := range []string{`"client_secret":"secret"`, `"admin_subjects":["sub"]`} {
		request("POST", valid[:len(valid)-1]+","+extra+"}", ct, false)
	}
	request("POST", valid+"{}", ct, false)
	request("POST", valid, "application/jsonx", false)
	request("POST", strings.Repeat(" ", 17000)+valid, ct, false)
	saved := request("POST", valid, ct, true)
	if writes != 1 || !saved.Pending || !saved.Settings.AutoLogin || saved.Active || model.C.OIDC.Enable || saved.Settings.ClientID != "app" || strings.Contains(string(stored), "fixture-only") {
		t.Fatal("save must only persist a pending public configuration")
	}
	if request("GET", "", "", true) != saved {
		t.Fatal("pending settings did not round-trip")
	}
	if err := model.ApplyPlatformOIDC(stored); err != nil {
		t.Fatal(err)
	}
	if active := request("GET", "", "", true); !active.Active || !model.C.OIDC.AutoLogin || active.Pending || active.Lock != "" {
		t.Fatal("unexpected applied state")
	}
	t.Setenv("OIDC_ENABLE", "false")
	request("POST", valid, ct, false)
	if writes != 1 {
		t.Fatal("overrode deployment settings")
	}
	raw, _ := json.Marshal(set{})
	if strings.Contains(string(raw), `"ai":`) {
		t.Fatal("retired AI configuration still exposed")
	}
}
