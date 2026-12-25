package audit

import (
	"strings"
	"testing"

	"Yearning-go/src/model"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

func TestQueuedAutoTaskRechecksTypeAndLimit(t *testing.T) {
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: &executionStore{}, SkipInitializeWithVersion: true}), &gorm.Config{DryRun: true, DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	previous := workOrderDB
	workOrderDB = func() *gorm.DB { return db }
	t.Cleanup(func() { workOrderDB = previous })
	source := model.CoreDataSource{SourceId: "src"}
	task := model.CoreAutoTask{SourceId: "src", DataBase: "app", Table: "events", Tp: 1, Status: 1, Affectrow: 7}
	order := model.CoreSqlOrder{Type: 1, SourceId: "src", DataBase: "app", Table: "events", SQL: "UPDATE events SET v=1 WHERE id=2"}
	if err := db.Callback().Query().After("gorm:query").Register("test:task", func(tx *gorm.DB) {
		switch dest := tx.Statement.Dest.(type) {
		case *model.CoreDataSource:
			*dest = source
		case *model.CoreAutoTask:
			stmt := tx.Statement
			if !strings.Contains(stmt.SQL.String(), "AND tp = ?") || len(stmt.Vars) < 4 || stmt.Vars[3] != 1 {
				t.Fatalf("missing operation constraint: %s %v", stmt.SQL.String(), stmt.Vars)
			}
			*dest = task
		default:
			t.Fatalf("unexpected read: %T", dest)
		}
		tx.RowsAffected = 1
	}); err != nil {
		t.Fatal(err)
	}
	if err := validateQueuedAutoTask(&order); err != nil || order.QueueLimit != 7 {
		t.Fatalf("missing task limit: %v", err)
	}
	task.Affectrow = 12
	if err := validateQueuedAutoTask(&order); err != nil || order.QueueLimit != 7 {
		t.Fatalf("weakened queue limit: %v", err)
	}
	task.Tp = 0
	if validateQueuedAutoTask(&order) == nil {
		t.Fatal("task type changed after submission")
	}
	task.Tp, task.Status = 1, 0
	if validateQueuedAutoTask(&order) == nil {
		t.Fatal("disabled task accepted")
	}
	task.Status = 1
	source.IsProduction = true
	if validateQueuedAutoTask(&order) == nil {
		t.Fatal("reclassified source accepted")
	}
	source.IsProduction = false
	order.SQL += "; DELETE FROM events WHERE id=1"
	if validateQueuedAutoTask(&order) == nil {
		t.Fatal("mixed operation accepted")
	}
}
