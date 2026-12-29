package settings

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"slices"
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
	oldMessage := model.GloMessage.Swap(&model.Message{Host: "mail.invalid", Key: "fixture-key", Password: "fixture-password"})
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
		{`{"message":{"host":"other.invalid"}}`, ""},
		{`{"message":{"host":"mail.invalid","web_hook":"https://other.invalid"}}`, ""},
		{`{"message":{"host":"mail.invalid","to_user":"test@example.invalid"}}`, "message"},
		{`{"other":{"query":true,"risk_policy":{"high":20,"critical":10}}}`, ""},
		{`{"other":{"query":false,"limit":24}}`, "close,other"},
		{`{"other":{"query":false,"limit":25}}`, "other"},
		{`{"message":{"host":"mail.invalid","mail":true}}`, "message"},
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

func TestCleanupScopeAndRelatedRecords(t *testing.T) {
	for _, query := range []bool{true, false} {
		u := delOrder{Date: []string{"2026-01-01 00:00", "2026-01-31 23:59"}, Tp: &query}
		if !u.valid() || (delOrder{Date: u.Date}).valid() || (delOrder{Date: []string{"2026-02-30 00:00", "2026-03-01 00:00"}, Tp: &query}).valid() {
			t.Fatal("invalid cleanup selection")
		}
		db, err := gorm.Open(mysql.New(mysql.Config{Conn: &settingPool{new(sql.DB)}, SkipInitializeWithVersion: true}), &gorm.Config{DisableAutomaticPing: true, DryRun: true, SkipDefaultTransaction: true, Logger: logger.Default.LogMode(logger.Silent)})
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Callback().Query().After("gorm:query").Register("test:orders", func(tx *gorm.DB) {
			sql := tx.Statement.SQL.String()
			vars := tx.Statement.Vars
			if len(vars) < 2 || vars[0] != u.Date[0] || vars[1] != u.Date[1] {
				t.Fatalf("lost date filter: %s %v", sql, vars)
			}
			tx.RowsAffected = 1
			if !strings.Contains(sql, "TRIM(work_id)") {
				*tx.Statement.Dest.(*int64) = 5
				return
			}
			if query {
				if !strings.Contains(sql, "status IN") || !slices.Equal(vars[2:], []any{3, 4}) {
					t.Fatalf("query scope: %s %v", sql, vars)
				}
			} else if !strings.Contains(sql, model.NoActiveBatch) || !strings.Contains(sql, "queue_state NOT IN") || !slices.Contains(vars, any("blocked")) || !slices.Contains(vars, any("sequenced")) {
				t.Fatalf("change scope: %s %v", sql, vars)
			}
			switch dest := tx.Statement.Dest.(type) {
			case *int64:
				*dest = 1
			case *[]cleanupOrder:
				if !strings.Contains(sql, "FOR UPDATE") {
					t.Fatal("missing lock")
				}
				*dest = []cleanupOrder{{ID: 42, WorkId: "W42"}}
			default:
				t.Fatalf("unexpected query %T", dest)
			}
		}); err != nil {
			t.Fatal(err)
		}
		var deleted []string
		failChild := false
		if err := db.Callback().Delete().After("gorm:delete").Register("test:delete", func(tx *gorm.DB) {
			if failChild {
				tx.AddError(errors.New("child failed"))
				return
			}
			table := tx.Statement.Table
			want := any("W42")
			if strings.HasSuffix(table, "_orders") {
				want = uint(42)
			}
			if !slices.Equal(tx.Statement.Vars, []any{want}) {
				t.Fatalf("%s: wrong IDs %v", table, tx.Statement.Vars)
			}
			deleted = append(deleted, table)
			tx.RowsAffected = 1
		}); err != nil {
			t.Fatal(err)
		}
		run := func(preview bool) error {
			var counts cleanupCounts
			err := db.Transaction(func(tx *gorm.DB) error { return cleanupOrders(tx, u, preview, &counts) })
			if err == nil && counts != (cleanupCounts{Matched: 1, Skipped: 4}) {
				t.Fatalf("wrong counts %+v", counts)
			}
			return err
		}
		if err := run(true); err != nil || len(deleted) > 0 {
			t.Fatalf("preview %v: %v", deleted, err)
		}
		failChild = true
		if err := run(false); err == nil || len(deleted) > 0 {
			t.Fatal("continued after child failure")
		}
		failChild = false
		if err := run(false); err != nil {
			t.Fatal(err)
		}
		want := []string{"core_rollbacks", "core_sql_records", "core_order_comments", "core_workflow_details", "core_order_relevants", "core_sql_revisions", "core_sql_orders"}
		if query {
			want = []string{"core_query_records", "core_query_orders"}
		}
		if !slices.Equal(want, deleted) {
			t.Fatalf("wrong cleanup tables %v", deleted)
		}
	}
}
