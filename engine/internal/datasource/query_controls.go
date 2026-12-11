package datasource

import (
	"context"
	"database/sql"
	"engine/api"
	"engine/postgresconn"
	"time"
)

type QueryLimits struct {
	Rows, Bytes, Concurrency int
	Duration                 time.Duration
}

type queryControls interface {
	QueryLimits(*api.AuditRole) QueryLimits
	ObserveQuery(context.Context, *sql.DB, *sql.Conn, *api.AuditRole, context.CancelCauseFunc) (func(), error)
}

func SQLQueryLimits(dbType int, rules *api.AuditRole) QueryLimits {
	if e, ok := For(dbType).(queryControls); ok {
		return e.QueryLimits(rules)
	}
	return QueryLimits{Duration: 30 * time.Second}
}

func ObserveSQLQuery(ctx context.Context, dbType int, db *sql.DB, conn *sql.Conn, rules *api.AuditRole, cancel context.CancelCauseFunc) (func(), error) {
	if e, ok := For(dbType).(queryControls); ok {
		return e.ObserveQuery(ctx, db, conn, rules, cancel)
	}
	return func() {}, nil
}

func (postgresqlEngine) QueryLimits(rules *api.AuditRole) QueryLimits {
	cfg := api.PostgresRules{}
	if rules != nil {
		cfg = rules.PostgresRules
	}
	rows, bytes, concurrency, duration := cfg.PostgresMaxResultRows, cfg.PostgresMaxResultBytes, cfg.PostgresMaxUserConcurrency, cfg.PostgresMaxTransactionMS
	if rows == 0 {
		rows = 10000
	}
	if bytes == 0 {
		bytes = 20 << 20
	}
	if concurrency == 0 {
		concurrency = 2
	}
	if duration == 0 {
		duration = 30000
	}
	return QueryLimits{Rows: rows, Bytes: bytes, Concurrency: concurrency, Duration: time.Duration(duration) * time.Millisecond}
}

func (postgresqlEngine) ObserveQuery(ctx context.Context, db *sql.DB, conn *sql.Conn, rules *api.AuditRole, cancel context.CancelCauseFunc) (func(), error) {
	cfg := api.PostgresRules{}
	if rules != nil {
		cfg = rules.PostgresRules
	}
	return postgresconn.Observe(ctx, db, conn, cfg, cancel)
}
