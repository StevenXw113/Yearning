package service

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"regexp"
	"strings"
	"sync"

	"Yearning-go/src/model"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/callbacks"
	"gorm.io/gorm/logger"
	"testing"

	"gorm.io/gorm/schema"
)

func TestMigrationModelsIncludeArchives(t *testing.T) {
	tables := make(map[string]*schema.Schema)
	for _, row := range coreModels {
		parsed, err := schema.Parse(row, &sync.Map{}, schema.NamingStrategy{})
		if err != nil {
			t.Fatal(err)
		}
		tables[parsed.Table] = parsed
	}
	for _, name := range []string{"core_sql_orders", "core_sql_orders_archive", "core_query_orders"} {
		if tables[name] == nil || tables[name].FieldsByDBName["real_name"] == nil || tables[name].FieldsByDBName["real_name"].DataType != "varchar(128)" {
			t.Errorf("%s must preserve the full SSO display name", name)
		}
	}
	// Role expansion can exceed the former 550-character limit on both the
	// assignment snapshot and the workflow action naming the next reviewers.
	for table, column := range map[string]string{"core_sql_orders": "assigned", "core_workflow_details": "action"} {
		for _, name := range []string{table, table + "_archive"} {
			if tables[name] == nil || tables[name].FieldsByDBName[column] == nil || tables[name].FieldsByDBName[column].DataType != "longtext" {
				t.Errorf("%s.%s must preserve large role snapshots", name, column)
			}
		}
	}
	for _, name := range []string{
		"core_sql_orders_archive", "core_sql_records_archive", "core_rollbacks_archive",
		"core_order_comments_archive", "core_workflow_details_archive", "core_query_records_archive",
	} {
		if tables[name] == nil {
			t.Errorf("startup upgrade migration omits %s", name)
		}
	}
	for name, columns := range map[string][]string{
		"core_sql_records_archive": {"execution_state", "attempt_state", "affected", "affected_known", "affect_unit", "rule_version", "rules_snapshot"},
		"core_rollbacks_archive":   {"recovery_plan"},
	} {
		if tables[name] == nil {
			continue
		}
		for _, column := range columns {
			if tables[name].FieldsByDBName[column] == nil {
				t.Errorf("startup upgrade migration omits %s.%s", name, column)
			}
		}
	}
}

// This pool records the actual GORM SQL and never opens a database connection.
type archiveSQLStore struct {
	statements   []archiveSQLStatement
	queryBatches int
}

type archiveSQLStatement struct {
	query string
	args  []any
}

func (*archiveSQLStore) PrepareContext(context.Context, string) (*sql.Stmt, error) {
	return nil, errors.New("unexpected prepare")
}
func (*archiveSQLStore) QueryContext(context.Context, string, ...any) (*sql.Rows, error) {
	return nil, errors.New("unexpected query")
}
func (*archiveSQLStore) QueryRowContext(context.Context, string, ...any) *sql.Row {
	panic("unexpected query row")
}
func (s *archiveSQLStore) ExecContext(_ context.Context, query string, args ...any) (sql.Result, error) {
	s.statements = append(s.statements, archiveSQLStatement{query, append([]any(nil), args...)})
	return driver.RowsAffected(1), nil
}
func (s *archiveSQLStore) BeginTx(context.Context, *sql.TxOptions) (gorm.ConnPool, error) {
	return &archiveSQLTx{s}, nil
}

type archiveSQLTx struct{ *archiveSQLStore }

func (*archiveSQLTx) Commit() error   { return nil }
func (*archiveSQLTx) Rollback() error { return nil }

func TestArchiveSQLUsesNamedColumns(t *testing.T) {
	store := &archiveSQLStore{}
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: store, SkipInitializeWithVersion: true}), &gorm.Config{
		DisableAutomaticPing: true,
		Logger:               logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Query().Replace("gorm:query", func(tx *gorm.DB) {
		if _, ok := tx.Statement.Dest.(*model.CoreSqlOrder); ok {
			tx.RowsAffected = 1
			return
		}
		store.queryBatches++
		ids := tx.Statement.Dest.(*[]uint)
		if store.queryBatches == 1 {
			*ids = []uint{1}
			tx.RowsAffected = 1
		}
	}); err != nil {
		t.Fatal(err)
	}
	previous := model.DB()
	model.UseDB(db)
	t.Cleanup(func() { model.UseDB(previous) })

	if moved, err := archiveOneOrder(t.Context(), "W-SQL-COLUMNS", "2025-01-01 00:00"); err != nil || !moved {
		t.Fatalf("archived=%v err=%v", moved, err)
	}
	if got := archiveQueryRecords(t.Context(), "2025-01-01 00:00"); got != 1 {
		t.Fatalf("archived query records = %d, want 1", got)
	}

	// Matching INSERT and SELECT names make physical column order irrelevant.
	pattern := regexp.MustCompile("^INSERT IGNORE INTO `([^`]+)` \\(([^)]+)\\) SELECT (.+) FROM `([^`]+)`(.*)$")
	want := map[string][]string{
		"core_sql_orders":       {"id", "work_id", "status"},
		"core_sql_records":      {"id", "work_id", "sql", "state", "affectrow", "time", "error", "execution_state", "attempt_state", "affected", "affected_known", "affect_unit", "rule_version", "rules_snapshot"},
		"core_rollbacks":        {"id", "work_id", "recovery_plan"},
		"core_order_comments":   {"id", "work_id"},
		"core_workflow_details": {"id", "work_id"},
		"core_query_records":    {"id", "work_id", "sql", "time", "audit"},
	}
	seen := make(map[string]bool)
	for _, statement := range store.statements {
		if !strings.HasPrefix(statement.query, "INSERT") {
			continue
		}
		match := pattern.FindStringSubmatch(statement.query)
		if match == nil {
			t.Errorf("archive copy must name INSERT and SELECT columns: %s", statement.query)
			continue
		}
		destination, inserted, selected, source, suffix := match[1], match[2], match[3], match[4], match[5]
		if destination != source+"_archive" || inserted != selected {
			t.Errorf("archive columns must map by name: %s", statement.query)
		}
		columns := make(map[string]bool)
		for _, column := range strings.Split(inserted, ",") {
			columns[strings.Trim(column, " `")] = true
		}
		for _, column := range want[source] {
			if !columns[column] {
				t.Errorf("archive SQL omits %s.%s", source, column)
			}
		}
		seen[source] = true
		if source == "core_query_records" {
			if suffix != " WHERE id IN (?)" || len(statement.args) != 1 || statement.args[0] != uint(1) {
				t.Errorf("query archive must copy the selected batch IDs: %#v", statement)
			}
		} else if suffix != " WHERE work_id = ?" || len(statement.args) != 1 || statement.args[0] != "W-SQL-COLUMNS" {
			t.Errorf("order archive must retain work ID predicate: %#v", statement)
		}
	}
	for source := range want {
		if !seen[source] {
			t.Errorf("missing named archive copy for %s", source)
		}
	}
}

func TestArchiveSkipsOrderRetriedAfterSelection(t *testing.T) {
	store := &archiveSQLStore{}
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: store, SkipInitializeWithVersion: true}), &gorm.Config{DisableAutomaticPing: true, Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	const cutoff = "2026-01-01 00:00"
	locked := false
	if err := db.Callback().Query().Replace("gorm:query", func(tx *gorm.DB) {
		switch dst := tx.Statement.Dest.(type) {
		case *[]string:
			*dst = []string{"retried"}
			tx.RowsAffected = 1
		case *model.CoreSqlOrder:
			if _, ok := tx.Statement.ConnPool.(*archiveSQLTx); !ok {
				t.Fatal("recheck outside transaction")
			}
			callbacks.BuildQuerySQL(tx)
			query := tx.Statement.SQL.String()
			for _, part := range []string{"FOR UPDATE", "`status` IN", "`date` <=", "queue_state NOT IN", "active.batch_id", "work_id ="} {
				if !strings.Contains(query, part) {
					t.Fatalf("missing %s: %s", part, query)
				}
			}
			locked = true
			// Retry committed before the lock. The row is now waiting and no longer matches.
			tx.RowsAffected = 0
		default:
			t.Fatalf("unexpected read: %T", dst)
		}
	}); err != nil {
		t.Fatal(err)
	}
	old := model.DB()
	model.UseDB(db)
	t.Cleanup(func() { model.UseDB(old) })
	if moved := archiveOrders(t.Context(), cutoff); moved != 0 || !locked || len(store.statements) != 0 {
		t.Fatalf("moved=%d locked=%t writes=%d", moved, locked, len(store.statements))
	}
}
