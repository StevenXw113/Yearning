package server

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"engine/api"
	"engine/internal/sqlcheck"
	"engine/internal/sqltext"
	"engine/queryguard"
	"engine/sqlpool"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

type nativeSQLSession struct {
	conn    *sql.Conn
	pool    *sqlpool.Lease
	options sqltext.Options
}

func (s *nativeSQLSession) Close() {
	_ = s.conn.Raw(func(any) error { return driver.ErrBadConn })
	s.conn.Close()
	s.pool.Close()
}

// Keep driver diagnostics in the error chain, never in a client-visible message.
type nativeConnectionError struct{ cause error }

func (e *nativeConnectionError) Error() string {
	return "原生数据源连接失败，请检查连接配置、权限、TLS 和网络"
}

func (e *nativeConnectionError) Unwrap() error { return e.cause }

// openNativeSQL pins lexer settings, native prepare and explain to one connection.
func openNativeSQL(ctx context.Context, src *api.DataSource, schema string, d sqltext.Dialect) (_ *nativeSQLSession, err error) {
	defer func() {
		if err != nil {
			err = &nativeConnectionError{cause: err}
		}
	}()
	var db *sqlpool.Lease
	if src == nil || (d != sqltext.Postgres && src.Ip == "") {
		return nil, fmt.Errorf("原生 SQL 审核需要可连接的数据源")
	}
	if d == sqltext.Postgres {
		db, err = connectPostgreSQL(ctx, src, schema)
	} else {
		db, err = mysqlPool(src, schema, ctx)
	}
	if err != nil {
		return nil, err
	}
	c, err := db.Conn(ctx)
	if err != nil {
		db.Close()
		return nil, err
	}
	s := &nativeSQLSession{conn: c, pool: db, options: sqltext.Options{Dialect: d}}
	if d == sqltext.Postgres {
		var v string
		err = c.QueryRowContext(ctx, "SHOW standard_conforming_strings").Scan(&v)
		s.options.EscapeStrings = strings.EqualFold(v, "off")
	} else {
		if schema != "" {
			_, err = c.ExecContext(ctx, "USE "+quoteIdent(schema))
			if err != nil {
				s.Close()
				return nil, err
			}
		}
		var mode string
		err = c.QueryRowContext(ctx, "SELECT @@SESSION.sql_mode").Scan(&mode)
		for _, v := range strings.Split(mode, ",") {
			switch v {
			case "NO_BACKSLASH_ESCAPES":
				s.options.NoBackslashEscapes = true
			case "ANSI_QUOTES":
				s.options.ANSIQuotes = true
			}
		}
	}
	if err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

func (s *nativeSQLSession) validate(ctx context.Context, text string) error {
	// Drivers send COM_STMT_PREPARE (MySQL) or Parse/Describe (pgx).
	// Never execute user SQL during audit, including DDL.
	p, err := s.conn.PrepareContext(ctx, text)
	if err != nil {
		return err
	}
	if err := p.Close(); err != nil {
		return err
	}
	if s.options.Dialect == sqltext.MySQL {
		return validateMySQLTimestampDefaults(ctx, s.conn, text, s.options)
	}
	return nil
}

func (s *nativeSQLSession) estimate(ctx context.Context, text string, t []sqltext.Token) (uint32, error) {
	cmd := sqltext.Command(t)
	if n := sqlcheck.ValueRows(t); n > 0 {
		return uint32(n), nil
	}
	if cmd != "UPDATE" && cmd != "DELETE" && cmd != "INSERT" && cmd != "REPLACE" && cmd != "SELECT" && cmd != "MERGE" {
		return 0, nil
	}
	q := "EXPLAIN FORMAT=JSON " + text
	if s.options.Dialect == sqltext.Postgres {
		q = "EXPLAIN (FORMAT JSON) " + text
	}
	var raw []byte
	if err := s.conn.QueryRowContext(ctx, q).Scan(&raw); err != nil {
		return 0, err
	}
	var plan any
	if err := json.Unmarshal(raw, &plan); err != nil {
		return 0, fmt.Errorf("执行计划解析失败: %w", err)
	}
	return planRows(plan, s.options.Dialect), nil
}

func planRows(plan any, d sqltext.Dialect) uint32 {
	max := float64(0)
	if d == sqltext.Postgres {
		if list, ok := plan.([]any); ok && len(list) == 1 {
			if root, ok := list[0].(map[string]any); ok {
				if node, ok := root["Plan"].(map[string]any); ok {
					if node["Node Type"] == "ModifyTable" {
						if children, ok := node["Plans"].([]any); ok {
							sum := float64(0)
							for _, c := range children {
								if m, ok := c.(map[string]any); ok {
									if n, ok := m["Plan Rows"].(float64); ok {
										sum += n
									}
								}
							}
							if sum >= math.MaxUint32 {
								return math.MaxUint32
							}
							return uint32(math.Ceil(sum))
						}
					} else if n, ok := node["Plan Rows"].(float64); ok {
						if n >= math.MaxUint32 {
							return math.MaxUint32
						}
						return uint32(math.Ceil(n))
					}
				}
			}
		}
	}
	var visit func(any)
	visit = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, v := range x {
				if k == "rows_produced_per_join" || k == "rows_examined_per_scan" || d == sqltext.Postgres && k == "Plan Rows" {
					if n, ok := v.(float64); ok && n > max {
						max = n
					}
				}
				visit(v)
			}
		case []any:
			for _, v := range x {
				visit(v)
			}
		}
	}
	visit(plan)
	if max >= math.MaxUint32 {
		return math.MaxUint32
	}
	return uint32(math.Ceil(max))
}

func checkNativeSQL(ctx context.Context, req *api.CheckRequest, d sqltext.Dialect) *api.CheckReply {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	s, err := openNativeSQL(ctx, req.Source, req.Schema, d)
	if err != nil {
		return &api.CheckReply{Error: "连接原生审核数据源失败: " + err.Error()}
	}
	defer s.Close()
	stmts, err := sqltext.Split(req.Sql, s.options)
	if err != nil {
		return &api.CheckReply{Error: "SQL 拆分失败: " + err.Error()}
	}
	return reviewNativeStatements(ctx, s, req, d, stmts)
}

func reviewNativeStatements(ctx context.Context, s *nativeSQLSession, req *api.CheckRequest, d sqltext.Dialect, stmts []string) *api.CheckReply {
	// Even EXPLAIN may evaluate immutable functions. PostgreSQL uses an isolated
	// read-only transaction; MySQL forbids even PREPARE DML in read-only mode.
	var txOptions *sql.TxOptions
	if d == sqltext.Postgres {
		txOptions = &sql.TxOptions{ReadOnly: true}
	}
	tx, err := s.conn.BeginTx(ctx, txOptions)
	if err != nil {
		return &api.CheckReply{Error: "无法开启原生只读审核事务"}
	}
	defer tx.Rollback()
	kind := "mysql"
	if d == sqltext.Postgres {
		kind = "postgres"
		if _, err := tx.ExecContext(ctx, "SET LOCAL search_path TO pg_catalog, pg_temp"); err != nil {
			return &api.CheckReply{Error: "无法隔离原生审核命名空间"}
		}
	}
	plan := reviewRules(req.RuleSet, d)
	if err := prepareNativePolicies(ctx, s, stmts, req.Schema, plan); err != nil {
		return &api.CheckReply{Error: err.Error()}
	}
	recs := make([]*api.Record, 0, len(stmts))
	additionalPolicies := map[string]*sqlPolicyShape{}
	for _, text := range stmts {
		tokens, err := sqltext.Scan(text, s.options)
		if err != nil {
			return &api.CheckReply{Error: err.Error()}
		}
		rec := auditTokens(tokens, d, text, req.Schema, req.RuleSet, plan)
		checkAdditionalSQLPolicies(ctx, s.conn, text, req.Schema, s.options, req.RuleSet, rec, false, additionalPolicies)
		advisePolicy(req.Source, rec)
		if err := nativeAuditSupported(tokens); err != nil {
			rec.Status, rec.Level, rec.Error = "不支持原生审核", 1, err.Error()
			recs = append(recs, rec)
			continue
		}
		safeSQL, err := queryguard.PrepareAudit(ctx, tx, text, req.Schema, kind)
		if err != nil {
			rec.Status, rec.Level, rec.Error = "不支持安全原生审核", 1, "原生审核无法证明 SQL 无规划副作用：仅支持普通基表、内置类型和允许的内置函数"
			if errors.Is(err, queryguard.ErrRelationUnavailable) {
				rec.Status, rec.Error = "表信息不可用", err.Error()
			} else if errors.Is(err, queryguard.ErrMetadataUnavailable) {
				rec.Status, rec.Error = "元数据读取失败", err.Error()
			}
			recs = append(recs, rec)
			continue
		}
		if err := s.validate(ctx, safeSQL); err != nil {
			rec.Status, rec.Level = "原生校验失败", 1
			rec.Error = "数据库原生语法/语义校验失败: " + err.Error()
		} else {
			rows, err := s.estimate(ctx, safeSQL, tokens)
			if err != nil {
				rec.Status, rec.Level = "执行计划失败", 1
				rec.Error = "数据库执行计划分析失败: " + err.Error()
			} else {
				rec.AffectRows = rows
				if over, limit := affectRowOverLimit(req.RuleSet, "dml", rows); over && (sqltext.Command(tokens) == "UPDATE" || sqltext.Command(tokens) == "DELETE" || sqltext.Command(tokens) == "INSERT" || sqltext.Command(tokens) == "REPLACE" || sqltext.Command(tokens) == "MERGE") {
					rec.Status, rec.Level = "审核不通过", 1
					rec.Error = fmt.Sprintf("预估影响行数 %d 超过规则集上限 %d", rows, limit)
					advisePolicy(req.Source, rec)
				}
			}
		}
		recs = append(recs, rec)
	}
	before := len(recs)
	recs = appendMultiDDLCheck(recs, stmts, req.RuleSet)
	recs = appendBatchPolicyCheck(recs, stmts, s.options, req.RuleSet)
	adviseBatch(req.Source, recs, before)
	return &api.CheckReply{Ok: true, Records: recs}
}
