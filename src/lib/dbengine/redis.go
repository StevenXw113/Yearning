package dbengine

import (
	"context"
	"errors"

	"Yearning-go/src/model"

	"engine/api"
	"engine/dba"
	"engine/rediscommand"
	"engine/ruleset"
)

func init() { register(model.DBTypeRedis, redisEngine{}) }

// redisEngine 是 Redis 的引擎实现。
// Redis 没有库表结构：「库」是逻辑库编号（db0..dbN），「表」是键。
type redisEngine struct{}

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

// TestConnection 用明文口令探活连接。
func (e redisEngine) TestConnection(ctx context.Context, src *model.CoreDataSource, password string) error {
	_, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceTest}, &password)
	return err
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

// ListDatabases 列出逻辑库编号（db0..dbN）。
func (e redisEngine) ListDatabases(ctx context.Context, src *model.CoreDataSource, hideExcluded bool) ([]string, error) {
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceDatabases, HideExcluded: hideExcluded}, nil)
	if err != nil {
		return nil, err
	}
	return rep.Names, nil
}

// ListCollections 列出逻辑库下的键：按默认 pattern 抽样（上限由 model.RedisScanLimit 兜底）。
func (e redisEngine) ListCollections(ctx context.Context, src *model.CoreDataSource, db string) ([]string, error) {
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceCollections, Database: db}, nil)
	if err != nil {
		return nil, err
	}
	return rep.Names, nil
}

// QueryTreeDatabases 查询页左树的「库」层节点。
func (e redisEngine) QueryTreeDatabases(ctx context.Context, src *model.CoreDataSource) ([]map[string]any, error) {
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceTreeDatabases}, nil)
	if err != nil {
		return nil, err
	}
	return rep.Nodes, nil
}

// QueryTreeCollections 查询页左树的「键」层节点：key 是键名，
// 前端据此生成 Redis 命令（见 front/src/views/query/tree.vue）。
func (e redisEngine) QueryTreeCollections(ctx context.Context, src *model.CoreDataSource, db string) ([]map[string]any, error) {
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceTreeCollections, Database: db}, nil)
	if err != nil {
		return nil, err
	}
	return rep.Nodes, nil
}

// TableFields Redis 键没有 schema，返回空。
func (e redisEngine) TableFields(ctx context.Context, src *model.CoreDataSource, db, table string) ([]FieldInfo, error) {
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceFields, Database: db, Object: table}, nil)
	if err != nil {
		return nil, err
	}
	return rep.Fields, nil
}

// TableIndexes Redis 没有索引概念，返回空。
func (e redisEngine) TableIndexes(ctx context.Context, src *model.CoreDataSource, db, table string) ([]IndexInfo, error) {
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceIndexes, Database: db, Object: table}, nil)
	if err != nil {
		return nil, err
	}
	return rep.Indexes, nil
}

// AdvisorTables Redis 没有表结构可供 AI 审阅。
func (e redisEngine) AdvisorTables(ctx context.Context, src *model.CoreDataSource, db string, tables []string) ([]string, error) {
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceAdvisor, Database: db, Tables: tables}, nil)
	if err != nil {
		return nil, err
	}
	return rep.Names, nil
}

// Highlight Redis 没有库/表/字段语义，暂无补全。
func (e redisEngine) Highlight(src *model.CoreDataSource, isField bool, db string) []map[string]string {
	ctx := context.Background()
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceHighlight, Database: db, IsField: isField}, nil)
	if err != nil {
		return nil
	}
	return rep.Suggestions
}

// ValidateChange 提交硬保底：命令必须是受支持的变更命令（查询命令走查询页）。
func (redisEngine) ValidateChange(_ *model.CoreDataSource, sql string, orderType int) error {
	if orderType != 1 {
		return errors.New("Redis 只支持 DML 变更工单类型")
	}
	kind, _, err := rediscommand.Validate(sql)
	if err != nil {
		return err
	}
	if kind == rediscommand.KindQuery {
		return errors.New("不是变更命令")
	}
	return nil
}

func (redisEngine) RequiresDBAApproval(command string) (bool, error) {
	requirement, err := dba.Check("redis", command)
	return requirement.Required, err
}

// SchemaSwitchSQL Redis 通过 SELECT 切换逻辑库，不存在切库语句。

// SQLDriver Redis 不走 database/sql。
