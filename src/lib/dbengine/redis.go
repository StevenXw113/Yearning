package dbengine

import (
	"errors"

	"Yearning-go/src/lib/vars"
	"Yearning-go/src/model"

	"engine/api"
	"engine/dba"
	"engine/rediscommand"
	"engine/ruleset"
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

func (redisEngine) RuleDialect() ruleset.Dialect { return ruleset.DialectRedis }

// SupportsRuleDefinition Redis 的规则集没有 Definition 形态。
func (redisEngine) SupportsRuleDefinition() bool { return false }

func (redisEngine) ValidateRuleDefinition(ruleset.Definition) error {
	return errors.New("该数据源类型不支持规则集定义")
}

func (redisEngine) DefinitionToRole(ruleset.Definition) (*api.AuditRole, error) {
	return nil, errors.New("该数据源类型不支持规则集定义")
}

func (redisEngine) RoleToDefinition(*api.AuditRole) (*ruleset.Definition, error) {
	return nil, errors.New("该数据源类型不支持规则集定义")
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

func (redisEngine) RequiresDBAApproval(command string) (bool, error) {
	requirement, err := dba.Check("redis", command)
	return requirement.Required, err
}
