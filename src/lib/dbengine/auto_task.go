package dbengine

import (
	"slices"
	"strings"

	"Yearning-go/src/lib/vars"
	"Yearning-go/src/model"
	"engine/mongodb"
	"engine/rediscommand"
	pg "github.com/pganalyze/pg_query_go/v6"
	"github.com/pingcap/tidb/pkg/parser"
	"github.com/pingcap/tidb/pkg/parser/ast"
	_ "github.com/pingcap/tidb/pkg/parser/test_driver"
	pgquery "github.com/wasilibs/go-pgquery"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// Persisted task IDs. Never reuse or renumber a value: 0..2 are legacy tasks.
const (
	taskInsert          = 0
	taskUpdate          = 1
	taskDelete          = 2
	taskInsertSelect    = 3
	taskUpsert          = 4
	taskReplace         = 5
	taskMerge           = 6
	taskInsertIgnore    = 7
	taskConflictNothing = 8
	taskSet             = 10
	taskHSet            = 11
	taskExpire          = 12
	taskDel             = 13
)

type TaskOperation struct {
	Value   int    `json:"value"`
	Label   string `json:"label"`
	Group   string `json:"group"`
	Engines []int  `json:"engines"`
}

// The manager, editor and runtime share the same operation allowlist. This is
// narrower than the engine's review catalog: no DDL, admin or DBA-only sources.
func TaskOperations() []TaskOperation {
	sql := []int{dbTypeMySQL, model.DBTypePostgreSQL}
	writes := []int{dbTypeMySQL, model.DBTypePostgreSQL, model.DBTypeMongoDB}
	redis := []int{model.DBTypeRedis}
	return []TaskOperation{
		{taskInsert, "INSERT", "data", writes},
		{taskUpdate, "UPDATE", "data", writes},
		{taskDelete, "DELETE", "data", writes},
		{taskInsertSelect, "INSERT … SELECT", "compound", sql},
		{taskUpsert, "UPSERT", "compound", sql},
		{taskReplace, "REPLACE", "compound", []int{dbTypeMySQL}},
		{taskMerge, "MERGE", "compound", []int{model.DBTypePostgreSQL}},
		{taskInsertIgnore, "INSERT IGNORE", "compound", []int{dbTypeMySQL}},
		{taskConflictNothing, "ON CONFLICT DO NOTHING", "compound", []int{model.DBTypePostgreSQL}},
		{taskSet, "SET", "key", redis},
		{taskHSet, "HSET", "key", redis},
		{taskExpire, "EXPIRE", "key", redis},
		{taskDel, "DEL", "key", redis},
	}
}

func TaskOperationByID(tp int) (TaskOperation, bool) {
	for _, op := range TaskOperations() {
		if op.Value == tp {
			return op, true
		}
	}
	return TaskOperation{}, false
}

func (op TaskOperation) Supports(dbType int) bool { return slices.Contains(op.Engines, dbType) }

func AutoTaskSource(source *model.CoreDataSource) bool {
	if source == nil || source.IsQuery == 1 || model.ProtectedSource(source) || model.TestChangeExempt(source) {
		return false
	}
	for _, op := range TaskOperations() {
		if op.Supports(source.DBType) {
			return true
		}
	}
	return false
}

// AutoTaskType is an operation, not the order's DDL/DML permission. Recheck the
// actual text at submission and dispatch, not a client-provided display summary.
func AutoTaskType(src *model.CoreDataSource, order *model.CoreSqlOrder) (int, bool) {
	if src == nil || order == nil || order.Type != vars.DML || order.DataBase == "" || order.Table == "" {
		return 0, false
	}
	change, err := ClassifyChange(src, order.SQL)
	if err != nil || change.Type != vars.DML {
		return 0, false
	}
	command := strings.ToUpper(change.ChangeOperation)
	switch src.DBType {
	case dbTypeMySQL:
		return mysqlTaskType(order, command)
	case model.DBTypePostgreSQL:
		return postgresTaskType(order, command)
	case model.DBTypeMongoDB:
		cmd, err := mongodb.ParseCommand(order.SQL)
		if err != nil || mongodb.CommandCollection(cmd) != order.Table || command == "UPDATE" && mongoUpsert(cmd) {
			return 0, false
		}
	case model.DBTypeRedis:
		cmd, err := rediscommand.Parse(order.SQL)
		if err != nil || len(cmd.AffectedKeys) != 1 || cmd.AffectedKeys[0] != order.Table {
			return 0, false
		}
	default:
		return 0, false
	}
	for _, op := range TaskOperations() {
		if op.Supports(src.DBType) && op.Label == command {
			return op.Value, true
		}
	}
	return 0, false
}

// MySQL and PostgreSQL share the same classification for simple, query-backed
// and conflict-handling inserts. Combinations need review, not a broader rule.
func insertType(query bool, special int) int {
	if query {
		if special != taskInsert {
			return -1
		}
		return taskInsertSelect
	}
	return special
}

func mysqlTaskType(order *model.CoreSqlOrder, command string) (int, bool) {
	stmts, _, err := parser.New().ParseSQL(order.SQL)
	if err != nil || len(stmts) == 0 {
		return 0, false
	}
	typ := -1
	for _, stmt := range stmts {
		var refs *ast.TableRefsClause
		var tp int
		switch s := stmt.(type) {
		case *ast.InsertStmt:
			if s.IsReplace && command != "REPLACE" || !s.IsReplace && command != "INSERT" {
				return 0, false
			}
			switch {
			case s.IsReplace:
				tp = taskReplace
			case s.IgnoreErr && len(s.OnDuplicate) > 0:
				return 0, false
			case s.IgnoreErr:
				tp = taskInsertIgnore
			case len(s.OnDuplicate) > 0:
				tp = taskUpsert
			default:
				tp = taskInsert
			}
			tp = insertType(s.Select != nil, tp)
			refs = s.Table
		case *ast.UpdateStmt:
			if command != "UPDATE" || s.IgnoreErr {
				return 0, false
			}
			refs, tp = s.TableRefs, taskUpdate
		case *ast.DeleteStmt:
			if command != "DELETE" || s.IsMultiTable || s.IgnoreErr {
				return 0, false
			}
			refs, tp = s.TableRefs, taskDelete
		default:
			return 0, false
		}
		if tp < 0 || typ >= 0 && typ != tp || refs == nil || refs.TableRefs == nil || refs.TableRefs.Right != nil {
			return 0, false
		}
		src, ok := refs.TableRefs.Left.(*ast.TableSource)
		if !ok {
			return 0, false
		}
		target, ok := src.Source.(*ast.TableName)
		if !ok || target.Name.O != order.Table || (target.Schema.O != "" && target.Schema.O != order.DataBase) {
			return 0, false
		}
		typ = tp
	}
	return typ, true
}

func postgresTaskType(order *model.CoreSqlOrder, command string) (int, bool) {
	tree, err := pgquery.Parse(order.SQL)
	if err != nil || len(tree.GetStmts()) == 0 {
		return 0, false
	}
	typ := -1
	for _, raw := range tree.Stmts {
		stmt := raw.GetStmt()
		var target *pg.RangeVar
		var tp int
		// A writable CTE can introduce a second operation or target.
		switch command {
		case "INSERT":
			s := stmt.GetInsertStmt()
			if s == nil || s.WithClause != nil {
				return 0, false
			}
			target, tp = s.Relation, taskInsert
			if s.OnConflictClause != nil {
				switch s.OnConflictClause.Action {
				case pg.OnConflictAction_ONCONFLICT_NOTHING:
					tp = taskConflictNothing
				case pg.OnConflictAction_ONCONFLICT_UPDATE:
					tp = taskUpsert
				default:
					return 0, false
				}
			}
			tp = insertType(s.SelectStmt != nil && len(s.SelectStmt.GetSelectStmt().GetValuesLists()) == 0, tp)
		case "UPDATE":
			s := stmt.GetUpdateStmt()
			if s == nil || s.WithClause != nil {
				return 0, false
			}
			target, tp = s.Relation, taskUpdate
		case "DELETE":
			s := stmt.GetDeleteStmt()
			if s == nil || s.WithClause != nil {
				return 0, false
			}
			target, tp = s.Relation, taskDelete
		case "MERGE":
			s := stmt.GetMergeStmt()
			if s == nil || s.WithClause != nil {
				return 0, false
			}
			target, tp = s.Relation, taskMerge
		default:
			return 0, false
		}
		if tp < 0 || typ >= 0 && typ != tp || target == nil || target.Catalogname != "" ||
			target.Relname != order.Table || (target.Schemaname != "" && target.Schemaname != order.DataBase) {
			return 0, false
		}
		typ = tp
	}
	return typ, true
}

// An update with upsert can insert a document instead of updating one.
func mongoUpsert(cmd bson.D) bool {
	for _, field := range cmd {
		switch field.Key {
		case "upsert":
			if field.Value != false {
				return true
			}
		case "updates":
			clauses, ok := field.Value.(bson.A)
			if !ok {
				return true
			}
			for _, value := range clauses {
				clause, ok := value.(bson.D)
				if !ok || mongoUpsert(clause) {
					return true
				}
			}
		}
	}
	return false
}
