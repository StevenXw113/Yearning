package personal

import (
	"Yearning-go/src/model"
	"context"
	"database/sql"
	"errors"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"testing"
)

type queryOrderStore struct {
	gorm.ConnPool
	stage                 string
	committed, rolledBack bool
}

func (s *queryOrderStore) BeginTx(context.Context, *sql.TxOptions) (gorm.ConnPool, error) {
	return &queryOrderTx{s}, nil
}

type queryOrderTx struct{ *queryOrderStore }

func (s *queryOrderTx) Commit() error {
	if s.stage == "commit" {
		return errors.New("commit")
	}
	s.committed = true
	return nil
}
func (s *queryOrderTx) Rollback() error { s.rolledBack = true; return nil }

func TestQueryOrderTransaction(t *testing.T) {
	for _, stage := range []string{"create", "missing id", "update", "no row", "commit", "success"} {
		t.Run(stage, func(t *testing.T) {
			store := &queryOrderStore{stage: stage}
			db, err := gorm.Open(mysql.New(mysql.Config{Conn: store, SkipInitializeWithVersion: true}), &gorm.Config{DisableAutomaticPing: true, SkipDefaultTransaction: true, Logger: logger.Default.LogMode(logger.Silent)})
			if err != nil {
				t.Fatal(err)
			}
			if err := db.Callback().Create().Replace("gorm:create", func(tx *gorm.DB) {
				if stage == "create" {
					tx.AddError(errors.New(stage))
					return
				}
				tx.RowsAffected = 1
				if stage != "missing id" {
					tx.Statement.Dest.(*model.CoreQueryOrder).ID = 17
				}
			}); err != nil {
				t.Fatal(err)
			}
			if err := db.Callback().Update().Replace("gorm:update", func(tx *gorm.DB) {
				if tx.Statement.Dest.(map[string]any)["work_id"] != "17" {
					t.Fatal("wrong order number")
				}
				if stage == "update" {
					tx.AddError(errors.New(stage))
					return
				}
				if stage != "no row" {
					tx.RowsAffected = 1
				}
			}); err != nil {
				t.Fatal(err)
			}
			var order model.CoreQueryOrder
			err = createQueryOrder(db, &order)
			ok := stage == "success"
			if (err == nil) != ok || store.committed != ok || store.rolledBack == ok || ok && order.WorkId != "17" {
				t.Fatalf("err=%v committed=%v rolledBack=%v", err, store.committed, store.rolledBack)
			}
		})
	}
}
