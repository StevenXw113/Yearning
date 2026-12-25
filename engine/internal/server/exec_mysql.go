package server

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"engine/governance"
	"engine/sqlpool"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"engine/api"

	mysql "github.com/go-sql-driver/mysql"

	"engine/internal/sqltext"
)

// mysqlConfig preserves certificate material for mysql.NewConnector.
func mysqlConfig(s *api.DataSource, db string) (*mysql.Config, error) {
	if s == nil || s.Ip == "" {
		return nil, fmt.Errorf("数据源 IP 为空")
	}
	user := s.Username
	if user == "" {
		user = "root"
	}
	cfg := mysql.NewConfig()
	cfg.User, cfg.Passwd, cfg.Net, cfg.Addr, cfg.DBName = user, s.Password, "tcp", net.JoinHostPort(s.Ip, fmt.Sprint(s.Port)), db
	cfg.Collation = "utf8mb4_general_ci"
	cfg.ParseTime, cfg.Loc = true, time.Local
	cfg.Timeout, cfg.ReadTimeout, cfg.WriteTimeout = 5*time.Second, 30*time.Second, 30*time.Second
	cfg.DialFunc = governance.Sockets.DialContext
	var err error
	cfg.TLS, err = mysqlTLSConfig(s)
	if err != nil {
		return nil, err
	}
	if cfg.TLS != nil {
		cfg.TLSConfig = "true"
	}
	return cfg, nil
}

func mysqlPool(s *api.DataSource, schema string, contexts ...context.Context) (*sqlpool.Lease, error) {
	encoded, err := json.Marshal(struct {
		Source *api.DataSource
		Schema string
	}{s, schema})
	if err != nil {
		return nil, err
	}
	key := fmt.Sprintf("mysql-native|%x", sha256.Sum256(encoded))
	cfg, err := mysqlConfig(s, schema)
	if err != nil {
		return nil, err
	}
	connector, err := mysql.NewConnector(cfg)
	if err != nil {
		return nil, err
	}
	ctx := context.Background()
	if len(contexts) > 0 && contexts[0] != nil {
		ctx = contexts[0]
	}
	return sqlpool.Acquire(ctx, key, func() (*sql.DB, error) { return sql.OpenDB(connector), nil })
}

// execSQL 执行 MySQL 工单：连接与切库后走共享骨架 execSQLStatements
// （事务、语法预检、影响行数上限），回滚两级方案的挂载在这里：
// binlog 抓取优先（capture 钩子），不可用时退回前镜像（buildRollback 钩子）。
func (e *Engine) execSQL(ctx context.Context, req *api.ExecRequest) (*api.ExecReply, error) {
	scanSession, err := openNativeSQL(ctx, req.Source, req.Order.DataBase, sqltext.MySQL)
	if err != nil {
		return &api.ExecReply{Error: "连接原生数据源失败: " + err.Error()}, nil
	}
	scanOptions := scanSession.options
	stmts, warnings, err := reviewMySQLExecution(ctx, scanSession, req)
	scanSession.Close()
	if err != nil {
		return &api.ExecReply{Error: err.Error(), ExecutionState: "not_started", AffectedKnown: true}, nil
	}

	// 配置摘要区分证书轮换，不把 TLS 对象序列化回 DSN。
	db, err := mysqlPool(req.Source, req.Order.DataBase, ctx)
	if err != nil {
		return &api.ExecReply{Ok: false, Error: "打开数据库失败: " + err.Error()}, nil
	}
	defer db.Close()
	if err := db.PingContext(ctx); err != nil {
		return &api.ExecReply{Ok: false, Error: "连接数据库失败: " + err.Error()}, nil
	}
	if req.Order.DataBase != "" {
		if _, err = db.ExecContext(ctx, "USE `"+escapeSQLIdent(req.Order.DataBase)+"`"); err != nil {
			return &api.ExecReply{Ok: false, Error: "切换库失败: " + err.Error()}, nil
		}
	}

	var buildRollback func(ctx context.Context, q rowQueryer, text string) (string, string)
	var capture func(ctx context.Context) ([]string, string)
	if req.Order.Backup == 1 {
		meta := newTableMeta(db.DB, req.Order.DataBase)
		if c, ok := newBinlogCapture(ctx, req.Source, db.DB, meta, req.Order.DataBase, stmts, scanOptions); ok {
			capture = func(ctx context.Context) ([]string, string) {
				return captureRollback(ctx, c, db.DB)
			}
		} else {
			// 前镜像构建器按查询连接缓存（db 与事务各一份，主键/列信息不重复查询）
			var rbDB, rbTx *rollbackBuilder
			buildRollback = func(ctx context.Context, q rowQueryer, text string) (string, string) {
				b := rbDB
				if _, isTx := q.(*sql.Tx); isTx {
					if rbTx == nil {
						rbTx = newRollbackBuilder(q, req.Order.DataBase)
					}
					b = rbTx
				} else if b == nil {
					rbDB = newRollbackBuilder(q, req.Order.DataBase)
					b = rbDB
				}
				b.options = scanOptions
				return b.build(ctx, text)
			}
		}
	}

	reply, err := execSQLStatements(ctx, db.DB, stmts, req, sqltext.MySQL, buildRollback, capture)
	if reply != nil {
		for _, warning := range warnings {
			attachRollbackWarning(reply.Records, warning)
		}
	}
	return reply, err
}

// 用目标会话的词法设置拆分工单，DDL 在执行前按当前规则复检整单。
func reviewMySQLExecution(ctx context.Context, session *nativeSQLSession, req *api.ExecRequest) ([]string, []string, error) {
	stmts, err := sqltext.Split(req.Order.Sql, session.options)
	if err != nil || len(stmts) == 0 {
		return nil, nil, errors.New("SQL 拆分失败")
	}
	for _, text := range stmts {
		tokens, err := sqltext.Scan(text, session.options)
		if err != nil {
			return nil, nil, err
		}
		switch sqltext.Command(tokens) {
		case "INSERT", "UPDATE", "DELETE", "REPLACE", "MERGE":
			continue
		}
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		check := reviewNativeStatements(ctx, session, &api.CheckRequest{
			Sql: req.Order.Sql, Schema: req.Order.DataBase, Source: req.Source, RuleSet: req.RuleSet, Mode: "write",
		}, sqltext.MySQL, stmts)
		if !check.Ok {
			return nil, nil, fmt.Errorf("执行前审核失败: %s", check.Error)
		}
		var warnings []string
		for _, rec := range check.Records {
			if rec.Level == 1 {
				return nil, nil, fmt.Errorf("执行前审核未通过: %s", rec.Error)
			}
			if rec.Error != "" {
				warnings = append(warnings, rec.Error)
			}
		}
		return stmts, warnings, nil
	}
	return stmts, nil, nil
}

// captureRollback 执行完成（含提交）后读取 binlog 位点并抓取整单回滚语句。
// 返回的 warning 非空表示回滚缺失/不完整，调用方必须呈现给审批人。
func captureRollback(ctx context.Context, blc *binlogCapture, db *sql.DB) ([]string, string) {
	if blc == nil {
		return nil, ""
	}
	end, ok := masterStatus(ctx, db)
	if !ok {
		return nil, "回滚抓取失败：执行后无法读取 binlog 位点，本工单没有自动回滚语句"
	}
	return blc.rollback(ctx, end)
}

// escapeSQLIdent 反引号内的反引号双写（MySQL 用反引号引用标识符）。
func escapeSQLIdent(s string) string {
	return strings.ReplaceAll(s, "`", "``")
}
