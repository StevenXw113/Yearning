package fetch_test

import (
	"Yearning-go/internal/handlertest"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/factory"

	"Yearning-go/src/model"
	"Yearning-go/src/router"
	"github.com/cookieY/yee"
	yeelogger "github.com/cookieY/yee/logger"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func objectAuthDB(t *testing.T, query func(*gorm.DB), create func(*gorm.DB)) {
	t.Helper()
	oldDB, oldGeneral, oldLogger := model.DB(), model.C.General, model.DefaultLogger
	t.Cleanup(func() {
		model.UseDB(oldDB)
		model.C.General = oldGeneral
		model.DefaultLogger = oldLogger

	})
	model.C.General.SecretKey = "object-authentication-test-secret"
	model.DefaultLogger = yeelogger.DefaultLogger
	i18n.MakeBuild(i18n.CN)

	db, err := gorm.Open(mysql.New(mysql.Config{Conn: checkNoSQL{t}, SkipInitializeWithVersion: true}), &gorm.Config{DisableAutomaticPing: true, SkipDefaultTransaction: true, Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Callback().Query().Replace("gorm:query", query); err != nil {
		t.Fatal(err)
	}
	if create != nil {
		if err = db.Callback().Create().Replace("gorm:create", create); err != nil {
			t.Fatal(err)
		}
	}
	model.UseDB(db)
}

func objectAuthRequest(t *testing.T, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	token, err := factory.JwtAuth(factory.Token{Username: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	app := yee.New()
	router.MountBusinessAPI(app, handlertest.Claims)
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	return rec
}

// Retired AI routes return their migration response before any datasource access.
func TestRetiredAIAdviceDoesNotAccessDataSources(t *testing.T) {
	for _, route := range []struct{ method, path string }{
		{http.MethodPut, "/api/v2/fetch/advisor"},
		{http.MethodPut, "/api/v2/fetch/text2sql"},
		{http.MethodPost, "/api/v2/chat"},
	} {
		t.Run(route.path, func(t *testing.T) {
			reads := 0
			objectAuthDB(t, func(tx *gorm.DB) { reads++; tx.AddError(errors.New("must not query")) }, nil)
			response := objectAuthRequest(t, route.method, route.path, `{"source_id":"private-source","data_base":"private"}`)
			if reads != 0 || response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"code":6001`) {
				t.Fatal("retired route accessed metadata or failed to return migration response")
			}
		})
	}
}

func TestOrderCommentRequiresObjectPermissionAndPersistedWrite(t *testing.T) {
	for _, tc := range []struct {
		name, owner, assigned, role string
		relevant                    model.JSON
		readErr, writeErr           error
		allowed                     bool
	}{
		{name: "owner", owner: "alice", allowed: true},
		{name: "assigned", owner: "bob", assigned: "alice", role: "approver", allowed: true},
		{name: "relevant", owner: "bob", relevant: model.JSON(`["alice"]`), role: "approver", allowed: true},
		{name: "revoked approver", owner: "bob", assigned: "alice", role: "auditor"},
		{name: "unrelated", owner: "bob"},
		{name: "unknown order", readErr: gorm.ErrRecordNotFound},
		{name: "read failure", owner: "alice", readErr: errors.New("driver-secret-canary")},
		{name: "write failure", owner: "alice", writeErr: errors.New("driver-secret-canary"), allowed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writes := 0
			objectAuthDB(t, func(tx *gorm.DB) {
				switch dest := tx.Statement.Dest.(type) {
				case *model.CoreMember:
					*dest = model.CoreMember{Username: "alice", ID: 1}
					return
				case *[]model.CoreMemberRole:
					*dest = []model.CoreMemberRole{{Role: tc.role}}
					return
				}
				order, ok := tx.Statement.Dest.(*model.CoreSqlOrder)
				if !ok {
					tx.AddError(errors.New("unexpected query"))
					return
				}
				*order = model.CoreSqlOrder{Username: tc.owner, Assigned: tc.assigned, Relevant: tc.relevant}
				if tc.readErr != nil {
					tx.AddError(tc.readErr)
				} else {
					tx.RowsAffected = 1
				}
			}, func(tx *gorm.DB) {
				writes++
				comment, ok := tx.Statement.Dest.(*model.CoreOrderComment)
				if !ok {
					t.Errorf("unexpected create %T", tx.Statement.Dest)
				} else if comment.Username != "alice" {
					t.Error("client-supplied commenter retained")
				}
				if tc.writeErr != nil {
					tx.AddError(tc.writeErr)
				} else {
					tx.RowsAffected = 1
				}
			})
			rec := objectAuthRequest(t, http.MethodPost, "/api/v2/fetch/comment", `{"work_id":"target","username":"mallory","comment":"synthetic comment"}`)
			wantWrites := 0
			if tc.allowed {
				wantWrites = 1
			}
			if writes != wantWrites {
				t.Fatalf("writes=%d want %d", writes, wantWrites)
			}
			wantSuccess := tc.allowed && tc.writeErr == nil
			if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"code":1200`) != wantSuccess || strings.Contains(rec.Body.String(), "driver-secret-canary") {
				t.Fatalf("unexpected comment response: %s", rec.Body.String())
			}
		})
	}
}
