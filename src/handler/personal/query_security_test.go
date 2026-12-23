package personal

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/lib/metrics"
	"Yearning-go/src/lib/permission"
	"Yearning-go/src/model"
	"github.com/cookieY/yee"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func querySecurityDB(t *testing.T, query func(*gorm.DB)) {
	t.Helper()
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: &autoTaskStore{}, SkipInitializeWithVersion: true}), &gorm.Config{DisableAutomaticPing: true, SkipDefaultTransaction: true, Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Callback().Query().Replace("gorm:query", query); err != nil {
		t.Fatal(err)
	}
	old := model.DB()
	model.UseDB(db)
	t.Cleanup(func() { model.UseDB(old); permission.InvalidateAll() })
}

func TestAllQueryMetadataDenyWithoutSourcePermission(t *testing.T) {
	oldGeneral := model.C.General
	t.Cleanup(func() { model.C.General = oldGeneral })
	model.C.General.SecretKey = "query-security-test-secret"
	i18n.MakeBuild(i18n.CN)
	for _, kind := range []int{0, model.DBTypeDoris, model.DBTypePostgreSQL, model.DBTypeMongoDB, model.DBTypeRedis, model.DBTypeHBase} {
		for _, tables := range []bool{false, true} {
			t.Run(fmt.Sprintf("engine_%d%s", kind, map[bool]string{false: "/schema", true: "/tables"}[tables]), func(t *testing.T) {
				permission.InvalidateAll()
				querySecurityDB(t, func(tx *gorm.DB) {
					switch dest := tx.Statement.Dest.(type) {
					case *model.CoreDataSource:
						*dest = model.CoreDataSource{SourceId: "private-source", DBType: kind}
					case *model.CoreGrained:
						*dest = model.CoreGrained{Group: model.JSON(`[]`)}
					default:
						tx.AddError(errors.New("permission denied"))
					}
					tx.RowsAffected = 1
				})
				token, err := factory.JwtAuth(factory.Token{Username: "no-access"})
				if err != nil {
					t.Fatal(err)
				}
				app := yee.New()
				app.Use(factory.JwtMiddleware(model.JwtSigningKey()))
				handler := FetchQueryDatabaseInfo
				if tables {
					handler = FetchQueryTableInfo
				}
				app.GET("/metadata", handler)
				req := httptest.NewRequest(http.MethodGet, "/metadata?source_id=private-source&schema=private", nil)
				req.Header.Set("Authorization", "Bearer "+token)
				rec := httptest.NewRecorder()
				app.ServeHTTP(rec, req)
				if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "无权访问") {
					t.Fatalf("must deny before connecting: %d %s", rec.Code, rec.Body.String())
				}
			})
		}
	}
}

func TestQueryAuditPersistenceFailureIsObservableAndRedacted(t *testing.T) {
	oldLogger := slog.Default()
	var logs bytes.Buffer
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(oldLogger) })
	querySecurityDB(t, func(tx *gorm.DB) { tx.AddError(errors.New("unexpected query")) })
	for _, failed := range []bool{false, true} {
		if err := model.DB().Callback().Create().Replace("gorm:create", func(tx *gorm.DB) {
			if failed {
				tx.AddError(errors.New("password=driver-secret-canary"))
			} else {
				tx.RowsAffected = 1
			}
		}); err != nil {
			t.Fatal(err)
		}
		before := metrics.QueryAuditFailuresTotal.Value()
		auditErr := saveQueryRecord(model.CoreQueryOrder{WorkId: "safe-order"}, "SELECT 'sql-secret-canary'", "source-secret-canary", "schema-secret-canary", 0, "audit-secret-canary")
		if (auditErr != nil) != failed {
			t.Fatal("audit persistence failure was not returned to the caller")
		}
		want := before
		if failed {
			want++
		}
		if got := metrics.QueryAuditFailuresTotal.Value(); got != want {
			t.Fatalf("failure count %d, want %d", got, want)
		}
	}
	if !strings.Contains(logs.String(), "query_audit_persist_failed") || !strings.Contains(logs.String(), "safe-order") {
		t.Fatalf("missing audit failure event: %s", logs.String())
	}
	for _, secret := range []string{"driver-secret-canary", "sql-secret-canary", "source-secret-canary", "schema-secret-canary", "audit-secret-canary"} {
		if strings.Contains(logs.String(), secret) {
			t.Fatalf("secret leaked in log: %s", logs.String())
		}
	}
}

func TestPermitQueryOrderFailsClosedOnDatabaseError(t *testing.T) {
	querySecurityDB(t, func(tx *gorm.DB) {
		if dest, ok := tx.Statement.Dest.(*model.CoreQueryOrder); ok {
			*dest = model.CoreQueryOrder{WorkId: "stale", Status: 2, ApprovalTime: time.Now().Format("2006-01-02 15:04")}
		}
		tx.AddError(errors.New("database unavailable"))
	})
	if _, ok := permitQueryOrder("alice"); ok {
		t.Fatal("database failure must not authorize")
	}
}

func TestQueryCommandCannotUseApprovalForAnotherSource(t *testing.T) {
	old := model.GloOther.Load()
	t.Cleanup(func() { model.GloOther.Store(old) })
	model.GloOther.Store(&model.Other{Query: true})
	querySecurityDB(t, func(tx *gorm.DB) {
		if dest, ok := tx.Statement.Dest.(*model.CoreQueryOrder); ok {
			*dest = model.CoreQueryOrder{Status: 2, SourceId: "newly-approved-source", ApprovalTime: time.Now().Format("2006-01-02 15:04")}
			tx.RowsAffected = 1
		} else {
			tx.AddError(errors.New("unexpected permission query"))
		}
	})
	for i := 0; i < 3; i++ {
		if _, ok := permitSourceQueryOrder("alice", "old-open-websocket-source"); ok {
			t.Fatal("old websocket accepted approval for another source")
		}
	}
}

func TestQueryCommandRechecksRevokedSourceGrant(t *testing.T) {
	old := model.GloOther.Load()
	t.Cleanup(func() { model.GloOther.Store(old) })
	model.GloOther.Store(&model.Other{Query: true})
	permission.InvalidateAll()
	granted := true
	querySecurityDB(t, func(tx *gorm.DB) {
		switch dest := tx.Statement.Dest.(type) {
		case *model.CoreQueryOrder:
			*dest = model.CoreQueryOrder{Status: 2, SourceId: "target", ApprovalTime: time.Now().Format("2006-01-02 15:04")}
		case *model.CoreGrained:
			*dest = model.CoreGrained{Group: model.JSON(`["query-group"]`)}
		case *model.CoreRoleGroup:
			grants := `{"query_source":[]}`
			if granted {
				grants = `{"query_source":["target"]}`
			}
			*dest = model.CoreRoleGroup{Permissions: model.JSON(grants)}
		default:
			tx.AddError(errors.New("unexpected query"))
		}
		tx.RowsAffected = 1
	})
	if _, ok := permitSourceQueryOrder("revoked-user", "target"); !ok {
		t.Fatal("valid grant rejected")
	}
	granted = false
	permission.InvalidateAll()
	for i := 0; i < 3; i++ {
		if _, ok := permitSourceQueryOrder("revoked-user", "target"); ok {
			t.Fatal("revoked grant still permits commands")
		}
	}
}

func TestQueryMetadataDatabaseFailureDoesNotConnect(t *testing.T) {
	oldGeneral := model.C.General
	t.Cleanup(func() { model.C.General = oldGeneral })
	model.C.General.SecretKey = "metadata-db-error-test-secret"
	querySecurityDB(t, func(tx *gorm.DB) {
		if dest, ok := tx.Statement.Dest.(*model.CoreDataSource); ok {
			*dest = model.CoreDataSource{SourceId: "target", DBType: model.DBTypeMongoDB}
		}
		tx.AddError(errors.New("metadata unavailable"))
	})
	token, err := factory.JwtAuth(factory.Token{Username: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	for _, handler := range []yee.HandlerFunc{FetchQueryDatabaseInfo, FetchQueryTableInfo} {
		app := yee.New()
		app.Use(factory.JwtMiddleware(model.JwtSigningKey()))
		app.GET("/metadata", handler)
		req := httptest.NewRequest(http.MethodGet, "/metadata?source_id=target&schema=private", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "无权访问") {
			t.Fatalf("metadata database error must fail closed: %s", rec.Body.String())
		}
	}
}
