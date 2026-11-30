package personal

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/lib/permission"
	"Yearning-go/src/model"

	"github.com/cookieY/yee"
	yeelogger "github.com/cookieY/yee/logger"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestRedisMetadataAuthorization(t *testing.T) {
	oldGeneral, oldDB, oldOther, oldLogger := model.C.General, model.DB(), model.GloOther.Load(), model.DefaultLogger
	t.Cleanup(func() {
		model.C.General, model.DefaultLogger = oldGeneral, oldLogger
		model.UseDB(oldDB)
		model.GloOther.Store(oldOther)
		permission.InvalidateAll()
	})
	i18n.MakeBuild(i18n.CN)
	model.C.General.SecretKey = "redis-metadata-authorization-test-secret"
	model.DefaultLogger = yeelogger.DefaultLogger
	model.GloOther.Store(&model.Other{Query: true})
	for _, tc := range []struct {
		name, path, approvedSource string
		permission                 bool
		handler                    yee.HandlerFunc
	}{
		{"database without permission", "/schema?source_id=target", "target", false, FetchQueryDatabaseInfo},
		{"keys without permission", "/tables?source_id=target&schema=db0", "target", false, FetchQueryTableInfo},
		{"detail without permission", "/detail?source_id=target&schema=db0&key=private", "target", false, FetchRedisKeyDetail},
		{"detail with another source approval", "/detail?source_id=target&schema=db0&key=private", "another", true, FetchRedisKeyDetail},
	} {
		t.Run(tc.name, func(t *testing.T) {
			permission.InvalidateAll()
			db, err := gorm.Open(mysql.New(mysql.Config{Conn: &autoTaskStore{}, SkipInitializeWithVersion: true}), &gorm.Config{
				DisableAutomaticPing: true, SkipDefaultTransaction: true, Logger: logger.Default.LogMode(logger.Silent),
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := db.Callback().Query().Replace("gorm:query", func(tx *gorm.DB) {
				switch dest := tx.Statement.Dest.(type) {
				case *model.CoreDataSource:
					// A nil connection must never be used before permission is checked.
					*dest = model.CoreDataSource{SourceId: "target", DBType: model.DBTypeRedis}
				case *model.CoreGrained:
					*dest = model.CoreGrained{Group: model.JSON(`["test-group"]`)}
				case *model.CoreRoleGroup:
					grants := `{"query_source":[]}`
					if tc.permission {
						grants = `{"query_source":["target"]}`
					}
					*dest = model.CoreRoleGroup{Permissions: model.JSON(grants)}
				case *model.CoreQueryOrder:
					*dest = model.CoreQueryOrder{SourceId: tc.approvedSource, Status: 2, ApprovalTime: time.Now().Format("2006-01-02 15:04")}
				default:
					tx.AddError(fmt.Errorf("unexpected query %T", dest))
					return
				}
				tx.RowsAffected = 1
			}); err != nil {
				t.Fatal(err)
			}
			model.UseDB(db)
			token, err := factory.JwtAuth(factory.Token{Username: "redis-metadata-no-access"})
			if err != nil {
				t.Fatal(err)
			}
			app := yee.New()
			app.Use(factory.JwtMiddleware(model.JwtSigningKey()))
			app.GET(strings.Split(tc.path, "?")[0], tc.handler)
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			req.Header.Set("Authorization", "Bearer "+token)
			rec := httptest.NewRecorder()
			app.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "无权访问该 Redis 数据源") {
				t.Fatalf("metadata permission must reject before connecting: HTTP %d %s", rec.Code, rec.Body.String())
			}
		})
	}
}
