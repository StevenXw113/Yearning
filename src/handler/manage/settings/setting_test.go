package settings

import (
	"context"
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

type settingPool struct{ gorm.ConnPool }
type settingTx struct{ *settingPool }

func (p *settingPool) BeginTx(context.Context, *sql.TxOptions) (gorm.ConnPool, error) {
	return &settingTx{p}, nil
}
func (*settingTx) Commit() error   { return nil }
func (*settingTx) Rollback() error { return nil }

func TestIndependentSettingsWrites(t *testing.T) {
	i18n.MakeBuild(i18n.CN)
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: &settingPool{new(sql.DB)}, SkipInitializeWithVersion: true}), &gorm.Config{DisableAutomaticPing: true, DryRun: true, SkipDefaultTransaction: true, Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	previousDB, previousLogger := model.DB(), model.DefaultLogger
	oldMessage := model.GloMessage.Swap(&model.Message{Key: "fixture-key", Password: "fixture-password"})
	oldOther := model.GloOther.Swap(&model.Other{Query: true, Limit: 23})
	t.Cleanup(func() {
		model.UseDB(previousDB)
		model.DefaultLogger = previousLogger
		model.GloOther.Store(oldOther)
		model.GloMessage.Store(oldMessage)
	})
	model.UseDB(db)
	model.DefaultLogger = yeelogger.DefaultLogger
	var writes []string
	if err := db.Callback().Update().After("gorm:update").Register("test:record", func(tx *gorm.DB) {
		switch tx.Statement.Model.(type) {
		case model.CoreQueryOrder:
			writes = append(writes, "close")
		case model.CoreGlobalConfiguration:
			sql := tx.Statement.SQL.String()
			for _, column := range []string{"message", "other", "brand", "oidc_provider", "ai"} {
				if strings.Contains(sql, "`"+column+"`") {
					writes = append(writes, column)
				}
			}
		default:
			t.Fatal("unexpected model")
		}
	}); err != nil {
		t.Fatal(err)
	}
	e := yee.New()
	e.POST("/setting", SuperSaveSetting)
	for _, tc := range []struct{ body, want string }{
		{`{}`, ""},
		{`{"message":{"host":"mail.invalid"}}`, "message"},
		{`{"other":{"query":true,"risk_policy":{"high":20,"critical":10}}}`, ""},
		{`{"other":{"query":false,"limit":24}}`, "close,other"},
		{`{"other":{"query":false,"limit":25}}`, "other"},
		{`{"message":{"mail":true}}`, "message"},
	} {
		writes = nil
		req := httptest.NewRequest("POST", "/setting", strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		var resp struct {
			Code int `json:"code"`
		}
		if json.Unmarshal(rec.Body.Bytes(), &resp) != nil || (resp.Code == 1200) != (tc.want != "") || strings.Join(writes, ",") != tc.want {
			t.Fatalf("expected %q, got %v (code %d)", tc.want, writes, resp.Code)
		}
	}
	if model.GloMessage.Load().Password != "fixture-password" || model.GloMessage.Load().Key != "fixture-key" || model.GloOther.Load().Limit != 25 {
		t.Fatal("overwrote an unrelated or masked field")
	}
}
