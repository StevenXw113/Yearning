package server

import (
	"context"
	"database/sql"
	"engine/dba"
	"engine/internal/postgrescheck"
	"engine/postgresconn"
	"engine/queryguard"
	"engine/sqlpool"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"engine/api"

	"engine/internal/sqltext"
)

// connectPostgreSQL uses the same explicit connection configuration as the app.
// The caller must close its lease after all operations complete.
func connectPostgreSQL(ctx context.Context, s *api.DataSource, schema string) (*sqlpool.Lease, error) {
	if s == nil {
		return nil, fmt.Errorf("PostgreSQL datasource is required")
	}
	if err := s.Connection.Validate("postgres"); err != nil {
		return nil, err
	}
	c := s.Connection.Postgres
	config := postgresconn.Config{Address: c.Address, Port: c.Port, Database: c.Database, SSLMode: c.SSLMode, Username: s.Username, Password: s.Password, Schema: schema, CA: s.Ca, Cert: s.Cert, Key: s.Key}
	return postgresconn.Acquire(ctx, config)
}

// PostgreSQL owns transaction grouping and outcome evidence. User transaction
// control cannot bypass the pre-commit affected-row check.
func (e *Engine) execPostgreSQL(ctx context.Context, req *api.ExecRequest) (*api.ExecReply, error) {
	if err := api.ValidateAuthorization(req.Order, req.Source, req.RuleSet, req.Authorization, time.Now()); err != nil {
		return postgresNotStarted(req.Order.Sql, err.Error()), nil
	}
	requirement, err := dba.Check("postgres", req.Order.Sql)
	if err != nil || requirement.Required && !dba.Valid(req.DBAApproval) {
		return postgresNotStarted(req.Order.Sql, "PostgresApprovalIntegrity：SQL 分类失败或 DBA 特批未完成"), nil
	}
	session, err := openNativeSQL(ctx, req.Source, req.Order.DataBase, sqltext.Postgres)
	if err != nil {
		return postgresNotStarted(req.Order.Sql, "PostgreSQL 执行连接不可用，请检查配置、权限及网络"), nil
	}
	defer session.Close()
	review, stmts := reviewPostgresSession(ctx, &api.CheckRequest{Sql: req.Order.Sql, Schema: req.Order.DataBase, Source: req.Source, RuleSet: req.RuleSet, Mode: "write"}, session.conn, session.options)
	if !review.Ok {
		return postgresNotStarted(req.Order.Sql, review.Error), nil
	}
	for _, rec := range review.Records {
		if rec.Level == 1 {
			return postgresNotStarted(req.Order.Sql, "执行前复核失败: "+rec.Error), nil
		}
	}
	if len(stmts) == 0 {
		return postgresNotStarted(req.Order.Sql, "没有可执行语句"), nil
	}
	if req.Authorization.ObjectsHash != api.PostgresReviewHash(review.Records) {
		return postgresNotStarted(req.Order.Sql, "PostgresApprovalIntegrity：审批后对象结构或依赖已改变，请重新审核"), nil
	}
	for _, stmt := range stmts {
		if (stmt.policy.Kind == "dml") != (req.Order.Type == 1) {
			return postgresNotStarted(req.Order.Sql, "PostgresReadOnlySemantics：工单类型与实际语句分类不一致，请拆分 DDL/DML"), nil
		}
	}
	cfg := postgresReviewRules(req.Source, req.RuleSet)
	ctx, cancelCause := context.WithCancelCause(ctx)
	defer cancelCause(nil)
	stopObserver, err := observePostgres(ctx, session, cfg, cancelCause)
	if err != nil {
		return postgresNotStarted(req.Order.Sql, "PostgresInstanceHealth：无法建立执行监控"), nil
	}
	defer stopObserver()
	ctx, executionCancel := context.WithTimeout(ctx, time.Duration(postgrescheck.TransactionMS(cfg))*time.Millisecond)
	defer executionCancel()
	records := make([]*api.Record, len(stmts))
	for i, stmt := range stmts {
		records[i] = &api.Record{Sql: stmt.original, Schema: req.Order.DataBase, Status: "未执行", ExecutionState: "not_started", AffectedKnown: true, AffectUnit: "row", Findings: review.Records[i].Findings, Plan: review.Records[i].Plan}
	}
	autocommit := len(stmts) == 1 && stmts[0].policy.Autocommit
	if autocommit {
		return execPostgresIndex(ctx, session.conn, stmts[0], records[0], cfg)
	}
	tx, err := session.conn.BeginTx(ctx, nil)
	if err != nil {
		return postgresNotStarted(req.Order.Sql, "PostgreSQL 开启执行事务失败"), nil
	}
	defer tx.Rollback()
	if err := setPostgresBudget(ctx, tx, cfg, true); err != nil {
		return postgresNotStarted(req.Order.Sql, "PostgresSessionTimeout：无法设置执行超时与锁预算"), nil
	}
	if err := postgresconn.ValidateContext(ctx, tx, cfg); err != nil {
		return postgresNotStarted(req.Order.Sql, err.Error()), nil
	}
	rollback := func(message string) *api.ExecReply {
		state := "rolled_back"
		if err := tx.Rollback(); err != nil {
			state = "unknown"
			message += "；事务回滚未能确认，禁止自动重试"
		}
		for _, rec := range records {
			if rec.ExecutionState == "not_started" {
				continue
			}
			rec.ExecutionState = state
			rec.Level = 1
			rec.Affected = 0
			rec.AffectedKnown = state == "rolled_back"
			if state == "rolled_back" {
				rec.Status = "事务已回滚"
			} else {
				rec.Status = "执行结果未知"
			}
			f := postgrescheck.Finding("PostgresCancellationCleanup", "engine", "PASS", "ALLOW", "", "ROLLBACK 已确认，连接随后销毁；不承诺 WAL、序列或外部副作用已撤销")
			if state == "unknown" {
				f.Status = "UNKNOWN"
				f.Action = "DENY"
				f.Message = "事务清理未能确认，必须对账，禁止重放"
			}
			rec.Findings = append(rec.Findings, f)
		}
		return &api.ExecReply{Error: message, Records: records, ExecutionState: state, AffectedKnown: state == "rolled_back", AffectUnit: "row"}
	}
	var affected uint64
	for i, stmt := range stmts {
		rec := records[i]
		// Recheck metadata on the executing transaction, under the same trusted
		// search_path used at review. Unsupported dependencies remain blocking.
		safeSQL, _, fingerprint, err := queryguard.PostgresSnapshot(ctx, tx, stmt.original, req.Order.DataBase, true)
		if err != nil || safeSQL != stmt.sql || fingerprint != stmt.fingerprint {
			return rollback("PostgresObjectResolution：执行前目标或依赖复核失败"), nil
		}
		rec.ExecutionState, rec.Status, rec.AffectedKnown = "unknown", "执行中", false
		start := time.Now()
		result, err := tx.ExecContext(ctx, safeSQL)
		rec.ExecTime = time.Since(start).String()
		if err != nil {
			rec.Error = postgresExecutionError(err)
			if cause := context.Cause(ctx); cause != nil && cause != context.Canceled && cause != context.DeadlineExceeded {
				rec.Error = cause.Error()
			}
			f := postgrescheck.Finding("PostgresTransactionFailure", "engine", "HIT", "DENY", "SQLSTATE_CLASSIFIED", rec.Error+"；本轮不自动重试整个事务或单条语句")
			f.Source = "driver"
			rec.Findings = append(rec.Findings, f)
			return rollback(rec.Error), nil
		}
		if stmt.policy.Kind == "dml" {
			n, err := result.RowsAffected()
			if err != nil || n < 0 {
				return rollback("PostgresPreCommitValidation：无法核实顶层影响行数，事务停止提交"), nil
			}
			rec.Affected = uint64(n)
			rec.AffectRows = uint32(min(uint64(n), uint64(math.MaxUint32)))
			rec.AffectedKnown = true
			affected += uint64(n)
			limit := cfg.PostgresMaxAffectRows
			if limit == 0 {
				limit = 1000
			}
			if req.RuleSet != nil && req.RuleSet.MaxAffectRows > 0 && (limit == 0 || uint64(req.RuleSet.MaxAffectRows) < uint64(limit)) {
				limit = int(req.RuleSet.MaxAffectRows)
			}
			if req.MaxAffectRows > 0 && uint64(req.MaxAffectRows) < uint64(limit) {
				limit = int(req.MaxAffectRows)
			}
			if limit > 0 && affected > uint64(limit) && advisory(req.Source) && cfg.PostgresMaxAffectRows > 0 && (req.MaxAffectRows == 0 || affected <= uint64(req.MaxAffectRows)) {
				rec.Level, rec.Error = 2, "规则提醒：累计顶层影响行数超过规则上限"
			} else if limit > 0 && affected > uint64(limit) {
				rec.Error = "PostgresPreCommitValidation：累计顶层影响行数超过规则上限，事务已停止提交"
				return rollback(rec.Error), nil
			}
		}
		verification, verifyErr := verifyPostgresBusiness(ctx, tx, stmt, req.Order.DataBase, cfg, req.Source.Production)
		if verifyErr != nil {
			rec.Error = verifyErr.Error()
			return rollback(rec.Error), nil
		}
		rec.Findings = append(rec.Findings, verification)
		rec.Status = "等待提交"
	}
	if err := tx.Commit(); err != nil {
		for _, rec := range records {
			rec.ExecutionState, rec.Status, rec.Level, rec.AffectedKnown = "unknown", "提交结果未知", 1, false
			rec.Error = "PostgresCommitOutcome：提交结果未能确认，需对账，禁止自动重试"
		}
		return &api.ExecReply{Error: "PostgresCommitOutcome：提交结果未知", Records: records, ExecutionState: "unknown", AffectUnit: "row"}, nil
	}
	known := true
	for _, rec := range records {
		rec.ExecutionState, rec.Status = "succeeded", "已执行"
		known = known && rec.AffectedKnown
	}
	return &api.ExecReply{Ok: true, Records: records, ExecutionState: "succeeded", Affected: affected, AffectedKnown: known, AffectUnit: "row"}, nil
}

func execPostgresIndex(ctx context.Context, conn *sql.Conn, stmt postgresStatement, rec *api.Record, cfg api.PostgresRules) (*api.ExecReply, error) {
	if err := setPostgresBudget(ctx, conn, cfg, false); err != nil {
		return postgresNotStarted(stmt.original, "PostgresSessionTimeout：无法设置并发建索引会话预算"), nil
	}
	safeSQL, _, fingerprint, err := queryguard.PostgresSnapshot(ctx, conn, stmt.original, rec.Schema, true)
	if err != nil || safeSQL != stmt.sql || fingerprint != stmt.fingerprint {
		return postgresNotStarted(stmt.original, "并发建索引执行前目标复核失败"), nil
	}
	rec.ExecutionState, rec.Status, rec.AffectedKnown = "unknown", "执行中", false
	start := time.Now()
	_, err = conn.ExecContext(ctx, safeSQL)
	rec.ExecTime = time.Since(start).String()
	if err != nil {
		rec.Error = postgresExecutionError(err) + "；PostgresIndexValidity：必须核实 INVALID 索引及唯一约束残留，禁止自动重试"
		rec.Status, rec.Level = "执行结果待核实", 1
		return &api.ExecReply{Error: rec.Error, Records: []*api.Record{rec}, ExecutionState: "unknown", AffectUnit: "row"}, nil
	}
	// The index name is resolved in the target relation's schema by PostgreSQL.
	t, _ := sqltext.Scan(stmt.original, sqltext.Options{Dialect: sqltext.Postgres})
	i := sqltext.Find(t, "INDEX", 0) + 1
	for i < len(t) && (t[i].Is("CONCURRENTLY") || t[i].Is("IF") || t[i].Is("NOT") || t[i].Is("EXISTS")) {
		i++
	}
	index, _ := sqltext.TableAt(t, i)
	on := sqltext.Find(t, "ON", 0)
	target, _ := sqltext.TableAt(t, on+1)
	var valid bool
	if index != nil && target != nil {
		schema := target.Schema
		if schema == "" {
			schema = rec.Schema
		}
		verifyCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		err = conn.QueryRowContext(verifyCtx, `SELECT i.indisvalid AND i.indisready AND i.indislive AND i.indrelid=pg_catalog.to_regclass($3)
FROM pg_catalog.pg_index i JOIN pg_catalog.pg_class c ON c.oid=i.indexrelid JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname=$1 AND c.relname=$2`, schema, index.Name, postgresQualified(schema, target.Name)).Scan(&valid)
		cancel()
	} else {
		err = fmt.Errorf("index identity unavailable")
	}
	if err != nil || !valid {
		rec.Error = "PostgresIndexValidity：命令已返回，但索引有效性尚未核实，禁止自动重试"
		rec.Status, rec.Level = "索引状态待核实", 1
		return &api.ExecReply{Error: rec.Error, Records: []*api.Record{rec}, ExecutionState: "unknown", AffectUnit: "row"}, nil
	}
	rec.ExecutionState, rec.Status = "succeeded", "已执行，索引有效"
	return &api.ExecReply{Ok: true, Records: []*api.Record{rec}, ExecutionState: "succeeded", AffectUnit: "row"}, nil
}
func postgresQualified(schema, name string) string {
	return `"` + strings.ReplaceAll(schema, `"`, `""`) + `"."` + strings.ReplaceAll(name, `"`, `""`) + `"`
}
func postgresExecutionError(err error) string {
	var server *pgconn.PgError
	if errors.As(err, &server) {
		return "PostgreSQL 拒绝语句（SQLSTATE " + server.Code + "）"
	}
	return "PostgreSQL 连接中断或执行超时"
}
func postgresNotStarted(text, message string) *api.ExecReply {
	return &api.ExecReply{Error: message, ExecutionState: "not_started", AffectedKnown: true, AffectUnit: "row", Records: []*api.Record{{Sql: text, Error: message, Level: 1, Status: "未执行", ExecutionState: "not_started", AffectedKnown: true, AffectUnit: "row"}}}
}
