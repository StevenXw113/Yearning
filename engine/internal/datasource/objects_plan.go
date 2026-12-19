package datasource

import (
	"context"
	"database/sql"
	"database/sql/driver"
	model "engine/internal/sourceconn"
	"engine/queryguard"
	"errors"
	"strings"
)

// Only plain EXPLAIN is issued; ANALYZE and data-changing statements are never accepted.
func inspectPlan(ctx context.Context, e SQLSession, src *model.CoreDataSource, r ObjectRequest) (*ObjectDetail, error) {
	text := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(r.SQL), ";"))
	words := strings.Fields(text)
	if len(words) == 0 {
		return nil, errors.New("请输入查询语句")
	}
	first := strings.ToLower(words[0])
	if first != "select" && first != "with" {
		return nil, errors.New("执行计划仅支持单条 SELECT / WITH 查询")
	}
	if err := queryguard.Check(text, e.Kind()); err != nil {
		return nil, err
	}
	db, err := e.OpenSQLQuery(ctx, src)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	defer func() { _ = conn.Raw(func(any) error { return driver.ErrBadConn }) }()
	tx, err := e.BeginSQLQuery(ctx, conn, r.Database)
	if err != nil {
		return nil, err
	}
	var q interface {
		queryguard.Queryer
		QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	} = conn
	if tx != nil {
		defer tx.Rollback()
		q = tx
	}
	prepared, err := queryguard.Prepare(ctx, q, text, r.Database, e.Kind())
	if err != nil {
		return nil, err
	}
	prefix := "EXPLAIN "
	if e.Kind() == "postgres" {
		prefix = "EXPLAIN (FORMAT JSON) "
	}
	rows, err := q.QueryContext(ctx, prefix+prepared)
	if err != nil {
		return nil, err
	}
	return scanObjectRows(rows)
}
