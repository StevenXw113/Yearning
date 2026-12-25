package server

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"engine/api"
	"engine/dba"
	"engine/internal/sqltext"
	mysql "github.com/go-sql-driver/mysql"
)

// Legacy helper: entry points use sqltext.Split and retain its diagnostics.
func splitDorisStatements(text string) []string {
	statements, _ := sqltext.Split(text, sqltext.Options{Dialect: sqltext.MySQL})
	return statements
}

func dorisOptions(mode string) sqltext.Options {
	options := sqltext.Options{Dialect: sqltext.MySQL}
	if bits, err := strconv.ParseUint(strings.TrimSpace(mode), 10, 64); err == nil {
		options.ANSIQuotes = bits&4 != 0
		options.NoBackslashEscapes = bits&(1<<20) != 0
		return options
	}
	for _, value := range strings.Split(mode, ",") {
		switch strings.ToUpper(strings.TrimSpace(value)) {
		case "ANSI_QUOTES":
			options.ANSIQuotes = true
		case "NO_BACKSLASH_ESCAPES":
			options.NoBackslashEscapes = true
		}
	}
	return options
}

// Dedicated sessions prevent partial-update or resource variables leaking between tasks.
func openDoris(ctx context.Context, src *api.DataSource, schema string) (*sql.DB, *sql.Conn, sqltext.Options, error) {
	options := sqltext.Options{Dialect: sqltext.MySQL}
	cfg, err := mysqlConfig(src, schema)
	if err != nil {
		return nil, nil, options, err
	}
	cfg.InterpolateParams = true
	connector, err := mysql.NewConnector(cfg)
	if err != nil {
		return nil, nil, options, err
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(0)
	conn, err := db.Conn(ctx)
	if err != nil {
		db.Close()
		return nil, nil, options, err
	}
	closeOnError := func(err error) (*sql.DB, *sql.Conn, sqltext.Options, error) {
		conn.Close()
		db.Close()
		return nil, nil, options, err
	}
	if err := conn.PingContext(ctx); err != nil {
		return closeOnError(err)
	}
	var mode string
	if err := conn.QueryRowContext(ctx, "SELECT @@SESSION.sql_mode").Scan(&mode); err != nil {
		return closeOnError(err)
	}
	return db, conn, dorisOptions(mode), nil
}

func (e *Engine) execDoris(ctx context.Context, req *api.ExecRequest) (*api.ExecReply, error) {
	statements, err := sqltext.Split(req.Order.Sql, sqltext.Options{Dialect: sqltext.MySQL})
	if err != nil || len(statements) == 0 {
		return dorisNotStarted(req.Order.Sql, "SQL 拆分失败"), nil
	}
	db, conn, options, err := openDoris(ctx, req.Source, req.Order.DataBase)
	if err != nil {
		return dorisNotStarted(req.Order.Sql, "Doris 连接失败，请检查配置、权限及网络"), nil
	}
	defer db.Close()
	defer conn.Close()
	statements, err = sqltext.Split(req.Order.Sql, options)
	if err != nil {
		return dorisNotStarted(req.Order.Sql, "SQL 与目标会话词法设置不兼容"), nil
	}
	if err := validateNativeDBA(statements, options, req.DBAApproval); err != nil {
		return dorisNotStarted(req.Order.Sql, err.Error()), nil
	}
	for _, text := range statements {
		tokens, err := sqltext.Scan(text, options)
		if err != nil {
			return dorisNotStarted(req.Order.Sql, "无法核实目标会话下的写入审批"), nil
		}
		cmd := sqltext.Command(tokens)
		if (cmd == "INSERT" || cmd == "UPDATE" || cmd == "DELETE") && !dba.Valid(req.DBAApproval) {
			return dorisNotStarted(req.Order.Sql, "Doris 写入必须完成 DBA 特批"), nil
		}
	}
	check := checkDorisConnection(ctx, &api.CheckRequest{Sql: req.Order.Sql, Schema: req.Order.DataBase, Source: req.Source, RuleSet: req.RuleSet}, conn, options)
	for _, rec := range check.Records {
		if rec.Level == 1 {
			return dorisNotStarted(req.Order.Sql, "执行前复核未通过: "+rec.Error), nil
		}
	}
	if !check.Ok {
		return dorisNotStarted(req.Order.Sql, check.Error), nil
	}
	records := make([]*api.Record, len(statements))
	for i, text := range statements {
		records[i] = &api.Record{Sql: text, Schema: req.Order.DataBase, Status: "未执行", ExecutionState: "not_started", AffectedKnown: true, AffectUnit: "row"}
	}
	for i, text := range statements {
		rec := records[i]
		rec.ExecutionState, rec.Status, rec.AffectedKnown = "unknown", "执行中", false
		started := time.Now()
		result, err := conn.ExecContext(ctx, text)
		rec.ExecTime = time.Since(started).String()
		if err != nil {
			var serverErr *mysql.MySQLError
			if errors.As(err, &serverErr) {
				switch serverErr.Number {
				case 1044, 1045, 1049, 1064, 1142, 1143, 1146, 1227:
					rec.ExecutionState, rec.Status = "failed", "执行失败"
					rec.Error = fmt.Sprintf("Doris 拒绝语句（错误码 %d）", serverErr.Number)
				default:
					// Doris may report commit/visibility timeouts as generic server errors.
					rec.Status = "执行结果未知"
					rec.Error = fmt.Sprintf("Doris 返回错误码 %d，提交结果尚未核实；禁止自动重试", serverErr.Number)
				}
			} else {
				rec.Status, rec.Error = "执行结果未知", "连接中断或超时，先核实 Doris 任务状态；禁止自动重试"
			}
			rec.Level = 1
			_ = conn.Raw(func(any) error { return driver.ErrBadConn })
			return dorisExecutionReply(false, rec.Error, records), nil
		}
		rec.ExecutionState, rec.Status = "succeeded", "已执行"
		tokens, _ := sqltext.Scan(text, options)
		cmd := sqltext.Command(tokens)
		if cmd == "INSERT" {
			if n, err := result.RowsAffected(); err == nil && n >= 0 {
				rec.Affected, rec.AffectedKnown = uint64(n), true
				rec.AffectRows = uint32(min(uint64(n), uint64(math.MaxUint32)))
			}
			if err := dorisInsertOutcome(ctx, conn, rec); err != nil {
				rec.ExecutionState, rec.Status, rec.Level, rec.Error = "unknown", "执行结果未知", 1, err.Error()
				return dorisExecutionReply(false, rec.Error, records), nil
			}
			if rec.Level == 1 {
				return dorisExecutionReply(false, rec.Error, records), nil
			}
		}
		limit := uint64(0)
		if req.RuleSet != nil {
			limit = uint64(req.RuleSet.MaxAffectRows)
			if req.Order.Type == 0 {
				limit = uint64(req.RuleSet.MaxDdlAffectRows)
			}
		}
		if limit > 0 && rec.AffectedKnown && rec.Affected > limit {
			if advisory(req.Source) && (req.MaxAffectRows == 0 || rec.Affected <= uint64(req.MaxAffectRows)) {
				rec.Level = 2
				rec.Error += fmt.Sprintf("规则提醒：实际影响行数 %d 超过上限 %d", rec.Affected, limit)
				continue
			}
			rec.Level, rec.Status, rec.Error = 1, "已执行，后续已中止", fmt.Sprintf("实际影响行数 %d 超过上限 %d；已提交的语句未回滚", rec.Affected, limit)
			return dorisExecutionReply(false, rec.Error, records), nil
		}
	}
	return dorisExecutionReply(true, "", records), nil
}

func dorisInsertOutcome(ctx context.Context, conn *sql.Conn, rec *api.Record) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	rows, err := conn.QueryContext(ctx, "SHOW LAST INSERT")
	if err != nil {
		return fmt.Errorf("INSERT 已发送，无法读取事务终态；禁止自动重试")
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil || len(columns) == 0 || len(columns) > 32 || !rows.Next() {
		return fmt.Errorf("INSERT 已发送，事务证据缺失；禁止自动重试")
	}
	values := make([]sql.RawBytes, len(columns))
	pointers := make([]any, len(columns))
	for i := range values {
		pointers[i] = &values[i]
	}
	if err := rows.Scan(pointers...); err != nil {
		return fmt.Errorf("INSERT 已发送，无法读取事务证据；禁止自动重试")
	}
	facts := map[string]string{}
	for i, column := range columns {
		if len(values[i]) > 4096 {
			return fmt.Errorf("INSERT 事务证据超过读取预算；禁止自动重试")
		}
		key := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(column, "_", ""), " ", ""))
		facts[key] = string(values[i])
	}
	if rows.Next() || rows.Err() != nil {
		return fmt.Errorf("INSERT 事务证据不完整；禁止自动重试")
	}
	status := facts["transactionstatus"]
	if status == "" {
		status = facts["status"]
	}
	txn := facts["transactionid"]
	if txn == "" {
		txn = facts["txnid"]
	}
	if id, err := strconv.ParseUint(txn, 10, 64); err != nil || id == 0 {
		return fmt.Errorf("INSERT 事务标识缺失；禁止自动重试")
	}
	if !strings.EqualFold(status, "VISIBLE") {
		return fmt.Errorf("INSERT 事务 %s 尚未核实可见终态；禁止自动重试", txn)
	}
	addDorisFinding(rec, api.DorisFinding{RuleID: "DORIS.DML.019", Status: "PASS", Action: "ALLOW", Message: "INSERT 事务 " + txn + " 已可见；业务数据验证尚未执行"})
	if loaded, err := strconv.ParseUint(facts["loadedrows"], 10, 64); err == nil {
		rec.Affected, rec.AffectedKnown = loaded, true
		rec.AffectRows = uint32(min(loaded, uint64(math.MaxUint32)))
	}
	if filtered, err := strconv.ParseUint(facts["filteredrows"], 10, 64); err == nil && filtered > 0 {
		rec.Level, rec.Status, rec.Error = 1, "已执行，后续已中止", fmt.Sprintf("INSERT 已可见但过滤 %d 行；需核实业务数据，已提交语句未回滚", filtered)
	}
	return nil
}

func dorisNotStarted(text, message string) *api.ExecReply {
	return &api.ExecReply{Error: message, ExecutionState: "not_started", AffectedKnown: true, AffectUnit: "row", Records: []*api.Record{{Sql: text, Status: "未执行", Error: message, Level: 1, ExecutionState: "not_started", AffectedKnown: true, AffectUnit: "row"}}}
}

func dorisExecutionReply(ok bool, message string, records []*api.Record) *api.ExecReply {
	reply := &api.ExecReply{Ok: ok, Error: message, ExecutionState: "succeeded", AffectedKnown: true, AffectUnit: "row", Records: records}
	if !ok {
		reply.ExecutionState = "failed"
	}
	succeeded := false
	for _, rec := range records {
		if math.MaxUint64-reply.Affected < rec.Affected {
			reply.Affected, reply.AffectedKnown = math.MaxUint64, false
		} else {
			reply.Affected += rec.Affected
		}
		reply.AffectedKnown = reply.AffectedKnown && rec.AffectedKnown
		succeeded = succeeded || rec.ExecutionState == "succeeded"
		if rec.ExecutionState == "unknown" {
			reply.ExecutionState = "unknown"
		}
	}
	if !ok && succeeded && reply.ExecutionState != "unknown" {
		reply.ExecutionState = "partial"
	}
	return reply
}
