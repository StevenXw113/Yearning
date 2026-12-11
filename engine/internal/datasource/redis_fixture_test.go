package datasource

import (
	"context"
	model "engine/internal/sourceconn"
)

func testRedisResult(name string, args []string, value any, mask string) *Query {
	return redisQueryWithLimit(name, args, value, mask, 1000)
}
func testRedisRead(get func(int) (model.RedisConn, error), schema, command, mask string) (*Query, error) {
	b, err := loadRedisQueryBudget()
	if err != nil {
		return nil, err
	}
	return testRedisReadBudget(get, schema, command, mask, b)
}
func testRedisReadBudget(get func(int) (model.RedisConn, error), schema, command, mask string, b redisQueryBudget) (*Query, error) {
	if b.Context == nil {
		b.Context = context.Background()
	}
	return runRedisCommandWithContextBudget(func(_ context.Context, db int) (model.RedisConn, error) { return get(db) }, schema, command, mask, b)
}
