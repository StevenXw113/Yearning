package dbengine

import (
	"context"
	"errors"

	"Yearning-go/src/model"
	"engine/rediscommand"
)

func init() { register(model.DBTypeRedis, redisEngine{}) }

type redisEngine struct{}

func (redisEngine) Kind() string { return "redis" }

func (redisEngine) ListDatabases(ctx context.Context, src *model.CoreDataSource) ([]string, error) {
	result, err := src.RedisDatabasesResult(ctx)
	return result.Names, err
}

func (redisEngine) ListCollections(ctx context.Context, src *model.CoreDataSource, db string) ([]string, error) {
	// Redis 的「表」就是键；按默认 pattern 抽样（上限由 model.RedisScanLimit 兜底）。
	n, err := rediscommand.ParseDB(db)
	if err != nil {
		return nil, err
	}
	result, err := src.RedisScanKeysResult(ctx, n, "", 0)
	return result.Names, err
}

func (redisEngine) DescribeTable(_ context.Context, _ *model.CoreDataSource, _, _ string) ([]Field, error) {
	// Redis 键没有 schema，返回空。
	return nil, nil
}

func (redisEngine) Highlight(_ *model.CoreDataSource, _ bool, _ string) []map[string]string {
	// Redis 没有库/表/字段语义，暂无补全。
	return nil
}

func (redisEngine) ValidateChange(_ *model.CoreDataSource, sql string) error {
	kind, _, err := rediscommand.Validate(sql)
	if err != nil {
		return err
	}
	if kind == rediscommand.KindQuery {
		return errors.New("不是变更命令")
	}
	return nil
}
