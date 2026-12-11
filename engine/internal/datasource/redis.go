package datasource

import (
	"context"
	"errors"

	model "engine/internal/sourceconn"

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
func (redisEngine) TestConnection(ctx context.Context, src *model.CoreDataSource, password string) error {
	if src == nil {
		return errors.New("数据源为空")
	}
	client, err := src.ConnectRedisWithContext(ctx, password, 0)
	if err != nil {
		return err
	}
	return client.Close()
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
func (redisEngine) ListDatabases(ctx context.Context, src *model.CoreDataSource, _ bool) ([]string, error) {
	result, err := src.RedisDatabasesResult(ctx)
	return result.Names, err
}

// ListCollections 列出逻辑库下的键：按默认 pattern 抽样（上限由 model.RedisScanLimit 兜底）。
func (redisEngine) ListCollections(ctx context.Context, src *model.CoreDataSource, db string) ([]string, error) {
	n, err := rediscommand.ParseDB(db)
	if err != nil {
		return nil, err
	}
	result, err := src.RedisScanKeysResult(ctx, n, "", 0)
	return result.Names, err
}

// QueryTreeDatabases 查询页左树的「库」层节点。
func (e redisEngine) QueryTreeDatabases(ctx context.Context, src *model.CoreDataSource) ([]map[string]any, error) {
	result, err := src.RedisDatabasesResult(ctx)
	if err != nil {
		return nil, err
	}
	return redisMetadataTree(result, "Schema", false), nil
}

// QueryTreeCollections 查询页左树的「键」层节点：key 是键名，
// 前端据此生成 Redis 命令（见 front/src/views/query/tree.vue）。
func (e redisEngine) QueryTreeCollections(ctx context.Context, src *model.CoreDataSource, db string) ([]map[string]any, error) {
	n, err := rediscommand.ParseDB(db)
	if err != nil {
		return nil, err
	}
	result, err := src.RedisScanKeysResult(ctx, n, "", model.RedisScanLimit)
	if err != nil {
		return nil, err
	}
	return redisMetadataTree(result, "Table", true), nil
}

func redisMetadataTree(result model.RedisMetadataResult, meta string, leaf bool) []map[string]any {
	nodes := treeNodes(result.Names, meta, leaf, model.DBTypeRedis)
	for _, node := range nodes {
		node["metadata_source"] = result.Source
		node["truncated"] = result.Truncated
		node["nodes_total"] = result.NodesTotal
		node["nodes_scanned"] = result.NodesScanned
	}
	return nodes
}

// TableFields Redis 键没有 schema，返回空。
func (redisEngine) TableFields(context.Context, *model.CoreDataSource, string, string) ([]FieldInfo, error) {
	return nil, nil
}

// TableIndexes Redis 没有索引概念，返回空。
func (redisEngine) TableIndexes(context.Context, *model.CoreDataSource, string, string) ([]IndexInfo, error) {
	return nil, nil
}

// AdvisorTables Redis 没有表结构可供 AI 审阅。
func (redisEngine) AdvisorTables(context.Context, *model.CoreDataSource, string, []string) ([]string, error) {
	return nil, errors.New("Redis 不支持表结构审阅")
}

// Highlight Redis 没有库/表/字段语义，暂无补全。
func (redisEngine) Highlight(*model.CoreDataSource, bool, string) []map[string]string { return nil }

// ValidateChange 提交硬保底：命令必须是受支持的变更命令（查询命令走查询页）。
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

func (redisEngine) RequiresDBAApproval(command string) (bool, error) {
	requirement, err := dba.Check("redis", command)
	return requirement.Required, err
}

// SchemaSwitchSQL Redis 通过 SELECT 切换逻辑库，不存在切库语句。
func (redisEngine) SchemaSwitchSQL(string) (string, error) {
	return "", errors.New("Redis 不支持切库语句")
}

// SQLDriver Redis 不走 database/sql。
func (redisEngine) SQLDriver() string { return "" }
