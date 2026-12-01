package server

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"engine/postgresconn"
	"fmt"

	"engine/api"

	"engine/internal/sqltext"
)

// connectPostgreSQL uses the same explicit connection configuration as the app.
// Cached pools are owned by the engine and must not be closed by request handlers.
func connectPostgreSQL(ctx context.Context, s *api.DataSource, schema string) (*sql.DB, error) {
	if s == nil {
		return nil, fmt.Errorf("PostgreSQL datasource is required")
	}
	if err := s.Connection.Validate("postgres"); err != nil {
		return nil, err
	}
	c := s.Connection.Postgres
	config := postgresconn.Config{Address: c.Address, Port: c.Port, Database: c.Database, SSLMode: c.SSLMode, Username: s.Username, Password: s.Password, Schema: schema, CA: s.Ca, Cert: s.Cert, Key: s.Key}
	encoded, err := json.Marshal(config)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(encoded)
	key := fmt.Sprintf("postgres|%x", digest)
	if pool, ok := execPools.Load(key); ok {
		return pool.(*sql.DB), nil
	}
	pool, err := postgresconn.Open(ctx, config)
	if err != nil {
		return nil, err
	}
	actual, loaded := execPools.LoadOrStore(key, pool)
	if loaded {
		pool.Close()
		return actual.(*sql.DB), nil
	}
	return pool, nil
}

// execPostgreSQL 执行 PostgreSQL 工单：PostgreSQL 方言拆分后走共享骨架 execSQLStatements
// （连接的 search_path 已在连接参数里）。与 MySQL 的关键差异：没有 binlog /
// 前镜像回滚（PostgreSQL 侧尚未实现，回滚语句留空）。
func (e *Engine) execPostgreSQL(ctx context.Context, req *api.ExecRequest) (*api.ExecReply, error) {
	scanSession, err := openNativeSQL(ctx, req.Source, req.Order.DataBase, sqltext.Postgres)
	if err != nil {
		return &api.ExecReply{Error: "连接原生数据源失败: " + err.Error()}, nil
	}
	stmts, err := sqltext.Split(req.Order.Sql, scanSession.options)
	scanOptions := scanSession.options
	scanSession.conn.Close()
	if err != nil || len(stmts) == 0 {
		return &api.ExecReply{Ok: false, Error: "SQL 拆分失败"}, nil
	}
	if err := validateNativeDBA(stmts, scanOptions, req.DBAApproval); err != nil {
		return rejectedDBAExecution(err.Error()), nil
	}

	db, err := connectPostgreSQL(ctx, req.Source, req.Order.DataBase)
	if err != nil {
		return &api.ExecReply{Ok: false, Error: "连接数据库失败: " + err.Error()}, nil
	}

	return execSQLStatements(ctx, db, stmts, req, sqltext.Postgres, nil, nil)
}
