package fetch_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/lib/permission"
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
		permission.InvalidateAll()
	})
	model.C.General.SecretKey = "object-authentication-test-secret"
	model.DefaultLogger = yeelogger.DefaultLogger
	i18n.MakeBuild(i18n.CN)
	permission.InvalidateAll()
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
	router.AddRouter(app)
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	return rec
}

func TestAIAdviceRequiresSourcePermissionBeforeConnection(t *testing.T) {
	for _, endpoint := range []string{"advisor", "text2sql"} {
		for _, source := range []string{"private-source", "", "source' OR 1=1 --"} {
			t.Run(endpoint+"/"+source, func(t *testing.T) {
				reads := 0
				objectAuthDB(t, func(tx *gorm.DB) {
					switch dest := tx.Statement.Dest.(type) {
					case *model.CoreGrained:
						*dest = model.CoreGrained{Group: model.JSON(`[]`)}
						tx.RowsAffected = 1
					case *model.CoreDataSource:
						reads++
						tx.AddError(errors.New("unpermitted source lookup"))
					default:
						tx.AddError(errors.New("unexpected query"))
					}
				}, nil)
				body := `{"source_id":"` + source + `","data_base":"private","tables":["users"],"sql":"SELECT 1","desc":"describe all fields"}`
				rec := objectAuthRequest(t, http.MethodPut, "/api/v2/fetch/"+endpoint, body)
				if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"code":5555`) {
					t.Fatalf("unauthorized AI metadata access: %s", rec.Body.String())
				}
				if reads != 0 {
					t.Fatalf("unauthorized request reached source connection lookup %d times", reads)
				}
			})
		}
	}
}

func TestAIAdviceSourceReadErrorFailsClosed(t *testing.T) {
	for _, endpoint := range []string{"advisor", "text2sql"} {
		t.Run(endpoint, func(t *testing.T) {
			reads := 0
			objectAuthDB(t, func(tx *gorm.DB) {
				switch dest := tx.Statement.Dest.(type) {
				case *model.CoreGrained:
					*dest = model.CoreGrained{Group: model.JSON(`["source-group"]`)}
				case *model.CoreRoleGroup:
					*dest = model.CoreRoleGroup{Permissions: model.JSON(`{"query_source":["allowed-source"]}`)}
				case *model.CoreDataSource:
					reads++
					*dest = model.CoreDataSource{SourceId: "allowed-source", DBType: model.DBTypePostgreSQL}
					tx.AddError(errors.New("driver-secret-canary"))
				default:
					tx.AddError(errors.New("unexpected query"))
				}
				tx.RowsAffected = 1
			}, nil)
			rec := objectAuthRequest(t, http.MethodPut, "/api/v2/fetch/"+endpoint, `{"source_id":"allowed-source","data_base":"private","tables":["users"],"sql":"SELECT 1"}`)
			if reads != 1 || rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "数据源不存在或暂时不可用") || strings.Contains(rec.Body.String(), "driver-secret-canary") {
				t.Fatalf("source read must reject before using populated destination: reads=%d %s", reads, rec.Body.String())
			}
		})
	}
}

func TestOrderCommentRequiresObjectPermissionAndPersistedWrite(t *testing.T) {
	for _, tc := range []struct {
		name, owner, assigned string
		relevant              model.JSON
		readErr, writeErr     error
		allowed               bool
	}{
		{name: "owner", owner: "alice", allowed: true},
		{name: "assigned", owner: "bob", assigned: "alice", allowed: true},
		{name: "relevant", owner: "bob", relevant: model.JSON(`["alice"]`), allowed: true},
		{name: "unrelated", owner: "bob"},
		{name: "unknown order", readErr: gorm.ErrRecordNotFound},
		{name: "read failure", owner: "alice", readErr: errors.New("driver-secret-canary")},
		{name: "write failure", owner: "alice", writeErr: errors.New("driver-secret-canary"), allowed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writes := 0
			objectAuthDB(t, func(tx *gorm.DB) {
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
