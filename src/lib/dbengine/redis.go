package dbengine

import (
	"errors"

	"Yearning-go/src/lib/vars"
	"Yearning-go/src/model"

	"engine/rediscommand"
)

func init() { register(model.DBTypeRedis, redisEngine{}) }

// redisEngine 是 Redis 的引擎实现。
// Redis 没有库表结构：「库」是逻辑库编号（db0..dbN），「表」是键。
type redisEngine struct{ remoteSource }

func (redisEngine) Kind() string { return "redis" }

func (redisEngine) DBType() int { return model.DBTypeRedis }

func (redisEngine) Policy() Policy {
	return Policy{
		KeyDetail: true,
		Retry:     RetryByEvidence,
		Query:     FlavorRedis,
	}
}

// ValidateConnection Redis 的地址在 connection 命名空间里，不回退读旧 ip/port。
func (redisEngine) ValidateConnection(src *model.CoreDataSource) error {
	if src == nil {
		return errors.New("数据源为空")
	}
	return src.Connection.Validate("redis")
}

func (redisEngine) classifyChange(_ *model.CoreDataSource, text string) (Change, error) {
	kind, args, err := rediscommand.Validate(text)
	if err != nil {
		return Change{}, err
	}
	if kind == rediscommand.KindQuery {
		return Change{}, errors.New("只读命令请使用查询入口")
	}
	// Even Redis management commands must use the existing DML permission.
	change := Change{Type: vars.DML}
	change.ChangeOperation = rediscommand.CommandName(args)
	return change, nil
}

func (e redisEngine) ValidateChange(src *model.CoreDataSource, text string, orderType int) error {
	return validateChangeType(e, src, text, orderType)
}
