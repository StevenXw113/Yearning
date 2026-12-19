package datasource

import (
	"context"
	"engine/api"
	model "engine/internal/sourceconn"
	"engine/mongoconn"
	"errors"
	"github.com/cookieY/sqlx"
	"strings"
)

func (e sqlEngine) Read(ctx context.Context, src *model.CoreDataSource, req *api.ReadRequest) (*api.QueryResult, error) {
	return sqlRead(ctx, For(e.DBType()), src, req)
}
func (e postgresqlEngine) Read(ctx context.Context, src *model.CoreDataSource, req *api.ReadRequest) (*api.QueryResult, error) {
	return sqlRead(ctx, e, src, req)
}
func sqlRead(ctx context.Context, e SQLSession, src *model.CoreDataSource, req *api.ReadRequest) (*api.QueryResult, error) {
	pool, err := e.OpenSQLQuery(ctx, src)
	if err != nil {
		return nil, err
	}
	defer pool.Close()
	runner := MultiSQLRunner{Context: ctx, Actor: req.Actor, Limit: req.Limit, Rules: req.RuleSet, SQL: req.SQL, InsulateWordList: wordMap(lowerList(strings.Split(src.InsulateWordList, ",")))}
	return runner.Run(sqlx.NewDb(pool.DB, e.SQLDriver()), req.Schema, e.DBType())
}
func (mongoEngine) Read(ctx context.Context, src *model.CoreDataSource, req *api.ReadRequest) (*api.QueryResult, error) {
	client, err := src.ConnectMongoContext(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = mongoconn.Close(ctx, client) }()
	return runMongoCommand(ctx, req.Limit, client, req.Schema, req.SQL, src.InsulateWordList)
}
func (redisEngine) Read(ctx context.Context, src *model.CoreDataSource, req *api.ReadRequest) (*api.QueryResult, error) {
	budget, err := loadRedisQueryBudget()
	if err != nil {
		return nil, err
	}
	budget.Context = ctx
	if req.Limit > 0 && req.Limit < budget.MaxRows {
		budget.MaxRows = req.Limit
	}
	return runRedisCommandWithContextBudget(func(ctx context.Context, db int) (model.RedisConn, error) {
		client, err := src.ConnectRedisContext(ctx, db)
		return client, err
	}, req.Schema, req.SQL, src.InsulateWordList, budget)
}
func (rejected) Read(context.Context, *model.CoreDataSource, *api.ReadRequest) (*api.QueryResult, error) {
	return nil, errors.New("未注册的数据源类型")
}
