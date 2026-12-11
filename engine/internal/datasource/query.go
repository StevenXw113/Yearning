package datasource

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"engine/api"
	model "engine/internal/sourceconn"
	"engine/postgresconn"
	"engine/sqlpool"
	"errors"
	"fmt"
)

func (e sqlEngine) OpenSQLQuery(ctx context.Context, src *model.CoreDataSource) (*sqlpool.Lease, error) {
	if err := e.ValidateConnection(src); err != nil {
		return nil, err
	}
	password := src.Password
	connector, err := model.MySQLConnector(model.DSN{
		Username: src.Username, Password: password, Host: src.IP, Port: src.Port,
		CA: src.CAFile, Cert: src.Cert, Key: src.KeyFile, DBType: e.DBType(),
	})
	if err != nil {
		return nil, err
	}
	identity := *src
	identity.Context = nil
	encoded, err := json.Marshal(identity)
	if err != nil {
		return nil, err
	}
	key := fmt.Sprintf("read-mysql|%x", sha256.Sum256(encoded))
	return sqlpool.Acquire(ctx, key, func() (*sql.DB, error) { return sql.OpenDB(connector), nil })
}

func (e sqlEngine) BeginSQLQuery(ctx context.Context, conn *sql.Conn, schema string, _ ...*api.AuditRole) (*sql.Tx, error) {
	setup, err := e.SchemaSwitchSQL(schema)
	if err != nil {
		return nil, err
	}
	return beginReadOnlyQuery(ctx, conn, setup)
}

func (e dorisEngine) OpenSQLQuery(ctx context.Context, src *model.CoreDataSource) (*sqlpool.Lease, error) {
	if err := e.ValidateConnection(src); err != nil {
		return nil, err
	}
	return e.sqlEngine.OpenSQLQuery(ctx, src)
}

func (e dorisEngine) BeginSQLQuery(ctx context.Context, conn *sql.Conn, schema string, _ ...*api.AuditRole) (*sql.Tx, error) {
	setup, err := e.SchemaSwitchSQL(schema)
	if err != nil {
		return nil, err
	}
	// Doris reads use a pinned session; MySQL's read-only transaction is unsupported.
	_, err = conn.ExecContext(ctx, setup)
	return nil, err
}

func (e postgresqlEngine) OpenSQLQuery(ctx context.Context, src *model.CoreDataSource) (*sqlpool.Lease, error) {
	if err := e.ValidateConnection(src); err != nil {
		return nil, err
	}
	return src.ConnectPostgreSQL(ctx, "")
}

func (postgresqlEngine) BeginSQLQuery(ctx context.Context, conn *sql.Conn, schema string, rules ...*api.AuditRole) (*sql.Tx, error) {
	if !IsValidIdentifier(schema) {
		return nil, errors.New("invalid schema name")
	}
	// queryguard qualifies business relations; keep implicit routine lookup in pg_catalog.
	tx, err := beginReadOnlyQuery(ctx, conn, "SET LOCAL search_path TO pg_catalog")
	if err != nil {
		return nil, err
	}
	cfg := api.PostgresRules{}
	if len(rules) > 0 && rules[0] != nil {
		cfg = rules[0].PostgresRules
	}
	if err := postgresconn.Configure(ctx, tx, cfg, true); err != nil {
		tx.Rollback()
		return nil, err
	}
	if err := postgresconn.ValidateContext(ctx, tx, cfg); err != nil {
		tx.Rollback()
		return nil, err
	}
	return tx, nil
}

func beginReadOnlyQuery(ctx context.Context, conn *sql.Conn, setup string) (*sql.Tx, error) {
	tx, err := conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, setup); err != nil {
		tx.Rollback()
		return nil, err
	}
	return tx, nil
}

func (mongoEngine) OpenSQLQuery(context.Context, *model.CoreDataSource) (*sqlpool.Lease, error) {
	return nil, errors.New("MongoDB 不支持 SQL 查询连接")
}
func (mongoEngine) BeginSQLQuery(context.Context, *sql.Conn, string, ...*api.AuditRole) (*sql.Tx, error) {
	return nil, errors.New("MongoDB 不支持 SQL 查询会话")
}
func (redisEngine) OpenSQLQuery(context.Context, *model.CoreDataSource) (*sqlpool.Lease, error) {
	return nil, errors.New("Redis 不支持 SQL 查询连接")
}
func (redisEngine) BeginSQLQuery(context.Context, *sql.Conn, string, ...*api.AuditRole) (*sql.Tx, error) {
	return nil, errors.New("Redis 不支持 SQL 查询会话")
}
func (rejected) OpenSQLQuery(context.Context, *model.CoreDataSource) (*sqlpool.Lease, error) {
	return nil, errors.New("dbengine: 未注册的数据源类型")
}
func (rejected) BeginSQLQuery(context.Context, *sql.Conn, string, ...*api.AuditRole) (*sql.Tx, error) {
	return nil, errors.New("dbengine: 未注册的数据源类型")
}
