package roles

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"Yearning-go/src/i18n"
	"Yearning-go/src/model"
	"github.com/cookieY/yee"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestRuleWritesRejectInvalidNamespaces(t *testing.T) {
	i18n.MakeBuild(i18n.CN)
	// DryRun and replaced callbacks ensure no database or network I/O.
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: new(sql.DB), SkipInitializeWithVersion: true}), &gorm.Config{DisableAutomaticPing: true, SkipDefaultTransaction: true, DryRun: true, Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	oldDB := model.DB()
	model.UseDB(db)
	t.Cleanup(func() { model.UseDB(oldDB) })
	var snapshot string
	writes, queries := 0, 0
	countWrite := func(*gorm.DB) { writes++ }
	if err := db.Callback().Create().Replace("gorm:create", countWrite); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Update().Replace("gorm:update", countWrite); err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Query().Replace("gorm:query", func(tx *gorm.DB) {
		queries++
		history, ok := tx.Statement.Dest.(*model.CoreRuleSetHistory)
		if !ok {
			t.Fatalf("unexpected read: %T", tx.Statement.Dest)
		}
		*history = model.CoreRuleSetHistory{ID: 1, RuleId: 7, Before: model.JSON(snapshot)}
		tx.RowsAffected = 1
	}); err != nil {
		t.Fatal(err)
	}
	e := yee.New()
	e.POST("/save", SuperSaveRoles)
	e.POST("/add", SuperRolesAdd)
	e.POST("/update", SuperRoleUpdate)
	e.POST("/restore", SuperRoleRollback)
	for _, invalid := range []string{
		`{"mongodb":{"typo":true}}`,
		`{"redis":{"typo":true}}`,
		`{"mongodb":{"MongoForbidWhere":true,"mongoforbidwhere":false}}`,
		`{"redis":{"RedisRequireTtl":true,"redis_require_ttl":false}}`,
		`{"mongodb":{"RuleLevel":{"MongoMaxAffectRows":"warn"}}}`,
		`{"redis":{"RuleLevel":{"RedisTypo":"warn"}}}`,
		`{"mongodb":{"RuleLevel":{"MongoForbidWhere":"off"}}}`,
		`{"redis":{"RuleLevel":{"RedisRequireTtl":"warning"}}}`,
		`{"mongodb":{"MongoMaxAffectRows":-1}}`,
		`{"redis":{"RedisMaxReadElements":-1}}`,
		`{"mongodb":{},"MongoDB":{}}`,
		`{"mongodb":{"MongoForbidWhere":true,"MongoForbidWhere":false}}`,
	} {
		for _, path := range []string{"/save", "/add", "/update", "/restore"} {
			t.Run(path+invalid, func(t *testing.T) {
				snapshot = invalid
				writes = 0
				queries = 0
				body := invalid
				if path == "/add" || path == "/update" {
					body = `{"id":7,"audit_role":` + invalid + "}"
				}
				if path == "/restore" {
					body = `{"id":1}`
				}
				req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
				req.Header.Set("Content-Type", "application/json")
				rec := httptest.NewRecorder()
				e.ServeHTTP(rec, req)
				var result struct {
					Code int `json:"code"`
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
					t.Fatalf("invalid response %s: %v", rec.Body.String(), err)
				}
				if rec.Code != http.StatusOK || result.Code == 1200 || writes != 0 {
					t.Fatalf("invalid configuration persisted: response=%s writes=%d", rec.Body.String(), writes)
				}
				wantQueries := 0
				if path == "/restore" {
					wantQueries = 1
				}
				if queries != wantQueries {
					t.Fatalf("unexpected reads=%d want=%d", queries, wantQueries)
				}
			})
		}
	}
}
