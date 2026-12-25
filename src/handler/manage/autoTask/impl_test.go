package autoTask

import (
	"database/sql"
	"encoding/json"
	"strings"
	"testing"

	"Yearning-go/src/model"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

// Only compile SQL. Never open a connection or submit a task.
func offlineDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: new(sql.DB), SkipInitializeWithVersion: true}), &gorm.Config{DryRun: true, DisableAutomaticPing: true, SkipDefaultTransaction: true})
	if err != nil {
		t.Fatal(err)
	}
	return db
}
func TestTaskFilters(t *testing.T) {
	db := offlineDB(t)
	var s taskSearch
	if err := json.Unmarshal([]byte(`{"expr":{"status":0,"tp":0,"text":"  order_1% "}}`), &s); err != nil || !s.valid() {
		t.Fatalf("invalid filter: %v", err)
	}
	stmt := s.filtered(db).Find(&[]model.CoreAutoTask{}).Statement
	if !strings.Contains(stmt.SQL.String(), "status = ? AND tp = ?") || len(stmt.Vars) != 6 || stmt.Vars[0] != "%order!_1!%%" || stmt.Vars[4] != 0 || stmt.Vars[5] != 0 {
		t.Fatalf("lost filter: %s %v", stmt.SQL.String(), stmt.Vars)
	}
	if strings.Contains((taskSearch{}).filtered(db).Find(&[]model.CoreAutoTask{}).Statement.SQL.String(), "WHERE") {
		t.Fatal("unexpected default filter")
	}
}
func TestTaskZeroValuesAndActivation(t *testing.T) {
	for _, action := range []string{"curd", "active"} {
		t.Run(action, func(t *testing.T) {
			db := offlineDB(t)
			var query string
			if err := db.Callback().Update().After("gorm:update").Register("test:record", func(tx *gorm.DB) { query = tx.Statement.SQL.String(); tx.RowsAffected = 1 }); err != nil {
				t.Fatal(err)
			}
			input := fetchAutoTask{Tp: action, Task: model.CoreAutoTask{ID: 3, TaskId: "demo", Name: "name", Source: "source", SourceId: "sid", IDC: "test", DataBase: "db", Table: "events"}}
			if !input.valid() {
				t.Fatal("zero values rejected")
			}
			if err := input.save(db); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(query, "`status`=?") || !strings.Contains(query, "id = ? AND task_id = ?") {
				t.Fatal(query)
			}
			for _, col := range []string{"tp", "affectrow", "table", "source_id", "data_base", "id_c"} {
				if strings.Contains(query, "`"+col+"`=?") != (action == "curd") {
					t.Fatalf("unexpected columns: %s", query)
				}
			}
			input.Task.TaskId = ""
			if input.valid() {
				t.Fatal("missing task ID could become an insert")
			}
		})
	}
}

func TestAutoTaskExplicitType(t *testing.T) {
	const fields = `{"tp":"curd","task":{"name":"sync","source":"src","source_id":"s","idc":"env","data_base":"db","table":"events","status":0`
	for _, tc := range []struct {
		suffix string
		valid  bool
	}{
		{"", false}, {`,"tp":null`, false}, {`,"tp":0`, true}, {`,"tp":1`, true}, {`,"tp":2`, true}, {`,"tp":3`, true}, {`,"tp":9`, false},
	} {
		input := newTaskInput()
		if err := json.Unmarshal([]byte(fields+tc.suffix+"}}"), &input); err != nil || input.valid() != tc.valid {
			t.Errorf("operation %q: valid=%v err=%v", tc.suffix, input.valid(), err)
		}
	}
}

func TestAutoTaskEngineScope(t *testing.T) {
	db := offlineDB(t)
	source := model.CoreDataSource{SourceId: "src"}
	if err := db.Callback().Query().After("gorm:query").Register("test:source", func(tx *gorm.DB) {
		switch dest := tx.Statement.Dest.(type) {
		case *model.CoreAutoTask:
			*dest = model.CoreAutoTask{ID: 1, TaskId: "rule", SourceId: "src", Tp: 5}
		case *model.CoreDataSource:
			*dest = source
		default:
			t.Fatalf("unexpected read %T", dest)
		}
		tx.RowsAffected = 1
	}); err != nil {
		t.Fatal(err)
	}
	input := fetchAutoTask{Tp: "curd", Task: model.CoreAutoTask{ID: 1, TaskId: "rule", SourceId: "src", Tp: 5, Status: 1}}
	if ok, err := input.supported(db); err != nil || !ok {
		t.Fatalf("MySQL REPLACE not accepted: %v", err)
	}
	source.DBType = model.DBTypePostgreSQL
	if ok, err := input.supported(db); err != nil || ok {
		t.Fatalf("PostgreSQL REPLACE accepted: %v", err)
	}
	input.Tp, input.Task.Tp = "active", 0
	if ok, err := input.supported(db); err != nil || ok {
		t.Fatalf("activation did not use stored operation: %v", err)
	}
	input.Task.Status = 0
	if ok, err := input.supported(db); err != nil || !ok {
		t.Fatalf("cannot disable outdated configuration: %v", err)
	}
}
