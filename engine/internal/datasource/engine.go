// Package dbengine 统一主程序侧的数据引擎适配层。
//
// 每个数据源类型（mysql / postgres / mongodb / redis / doris）注册一个 Engine，
// 散落在各 handler 里的 `switch s.DBType` 分支收敛成接口调用：handler 只认
// dbengine.For(dbType)，不认识具体引擎。引擎之间的差异（方言、连接方式、
// 规则集形态、执行策略）全部由本包回答。
//
// 规则审核**不在这里**：它由引擎 HTTP 通道按 kind 统一分派；本包负责元数据、
// 补全、提交硬保底、连接探活与执行策略。
//
// 本包不得 import handler 包（common/fetch/audit/personal），否则会让 handler
// 反过来 import 本包时成环。
package datasource

import (
	"context"
	"database/sql"
	"engine/sqlpool"

	model "engine/internal/sourceconn"

	"engine/api"
	"engine/ruleset"
)

// FieldInfo 表字段详情（前端「表结构」契约）。
// gorm 列名与 MySQL SHOW FULL FIELDS 的输出对齐。
type FieldInfo = api.FieldInfo
type IndexInfo = api.IndexInfo

// Flavor 查询页的执行通道：SQL 走 database/sql，MongoDB / Redis / HBase 走各自的命令执行器。
type Flavor int

const (
	// FlavorUnknown 未注册的数据源类型。
	FlavorUnknown Flavor = iota
	// FlavorSQL 语句经 database/sql 执行。
	FlavorSQL
	// FlavorMongo MongoDB 命令执行器。
	FlavorMongo
	// FlavorRedis Redis 命令执行器。
	FlavorRedis
	FlavorHBase
)

// RetryMode 失败工单的重试/跳过策略。
type RetryMode int

const (
	// RetryUnsupported 未注册策略时拒绝重试。
	RetryUnsupported RetryMode = iota
	// RetryByRemainingSQL 按已执行语句续跑剩余 SQL（MySQL）。
	RetryByRemainingSQL
	// RetryByEvidence 仅在全部执行记录均为 not_started 时重试完整命令。
	RetryByEvidence
)

// Policy 描述引擎在主程序侧的行为策略（取代散落在各 handler 的 db_type 分支）。
type Policy struct {
	ApprovalBinding bool
	// SupportsDDL 该引擎出现在「DDL 工单」入口（Redis 只有变更入口）。
	SupportsDDL bool
	// OnlineSchemaChange 支持 gh-ost 在线变更（仅 MySQL）。
	OnlineSchemaChange bool
	// GlobalRowLimit 规则集通用 MaxAffectRows 对该引擎生效（SQL 家族）。
	GlobalRowLimit bool
	// Retry 失败工单的重试/跳过策略。
	Retry RetryMode
	// DocumentModel 文档模型（AI 提示词按文档场景选模板；MongoDB）。
	DocumentModel bool
	// KeyDetail 支持按键查看详情（Redis）。
	KeyDetail bool
	// Query 查询页走的执行通道。
	Query Flavor
}

// Engine 是数据源引擎在主程序侧的能力集合。
// 未实现的能力必须显式报错，不得静默返回空——让「漏实现」在调用处立刻暴露。
type Engine interface {
	Identity
	ConnectionTester
	RuleConverter
	MetadataReader
	ObjectReader
	QueryTreeReader
	ChangeValidator
	SQLSession
	Read(context.Context, *model.CoreDataSource, *api.ReadRequest) (*api.QueryResult, error)
	// SchemaSwitchSQL 会话切库语句（SQL 家族）。
	SchemaSwitchSQL(schema string) (string, error)
}

type Identity interface {
	// Kind 引擎方言标识（与引擎目录一致）。
	Kind() string
	// DBType 数据源类型编号（前端左树节点的 db_type 字段）。
	DBType() int
	// Policy 该引擎在主程序侧的行为策略。
	Policy() Policy
}

type ConnectionTester interface {
	// ValidateConnection 校验数据源的连接配置是否符合该引擎的契约。
	ValidateConnection(src *model.CoreDataSource) error
	// TestConnection 用明文口令探活该引擎的连接。
	TestConnection(ctx context.Context, src *model.CoreDataSource, password string) error
}

type RuleConverter interface {
	// RuleDialect 该引擎绑定的规则集方言。
	RuleDialect() ruleset.Dialect
	// SupportsRuleDefinition 该引擎的规则集是否支持 Definition 形态（MongoDB）。
	SupportsRuleDefinition() bool
	// ValidateRuleDefinition 校验该引擎的规则集 Definition。
	ValidateRuleDefinition(def ruleset.Definition) error
	// DefinitionToRole 把该引擎的规则集 Definition 转成引擎请求规则。
	DefinitionToRole(def ruleset.Definition) (*api.AuditRole, error)
	// RoleToDefinition 把引擎请求规则转回该引擎的规则集 Definition。
	RoleToDefinition(role *api.AuditRole) (*ruleset.Definition, error)
}

type MetadataReader interface {
	// ListDatabases 列出库。hideExcluded 为真时按数据源的排除库列表过滤。
	ListDatabases(ctx context.Context, src *model.CoreDataSource, hideExcluded bool) ([]string, error)
	// ListCollections 列出某库下的表/集合/键。
	ListCollections(ctx context.Context, src *model.CoreDataSource, db string) ([]string, error)
	TableReader
	// AdvisorTables 列出供 AI 审阅的表结构摘要（只取结构不取业务数据）。
	AdvisorTables(ctx context.Context, src *model.CoreDataSource, db string, tables []string) ([]string, error)
}

type TableReader interface {
	// TableFields 列出表字段详情（前端「表结构」契约）。
	TableFields(ctx context.Context, src *model.CoreDataSource, db, table string) ([]FieldInfo, error)
	// TableIndexes 列出索引行（前端「索引」契约）。
	TableIndexes(ctx context.Context, src *model.CoreDataSource, db, table string) ([]IndexInfo, error)
}

type ObjectReader interface {
	Policy() Policy
	ObjectTabs() []string
	InspectObject(ctx context.Context, src *model.CoreDataSource, request ObjectRequest) (*ObjectDetail, error)
}

type QueryTreeReader interface {
	// QueryTreeDatabases 列出查询页左树的「库」层节点。
	QueryTreeDatabases(ctx context.Context, src *model.CoreDataSource) ([]map[string]any, error)
	// QueryTreeCollections 列出查询页左树的「表/集合/键」层节点。
	QueryTreeCollections(ctx context.Context, src *model.CoreDataSource, db string) ([]map[string]any, error)
	// Highlight 返回给前端 monaco 的建议：vl=插入文本，meta 仅作分组说明（Schema/Table/Fields）。
	Highlight(src *model.CoreDataSource, isField bool, db string) []map[string]string
}

type ChangeValidator interface {
	// ValidateChange 提交时的硬保底：不读规则集、不依赖引擎在线。
	ValidateChange(src *model.CoreDataSource, sql string) error

	// RequiresDBAApproval 该命令是否需要 DBA 特批。
	RequiresDBAApproval(command string) (bool, error)
}

type SQLSession interface {
	Kind() string
	DBType() int
	// SQLDriver 该引擎在 database/sql 下的驱动名（仅 SQL 家族）。
	SQLDriver() string
	// OpenSQLQuery 打开查询连接池；口令来自持久化数据源，由实现解密。
	OpenSQLQuery(ctx context.Context, src *model.CoreDataSource) (*sqlpool.Lease, error)
	// BeginSQLQuery 在固定连接上准备查询环境。返回 nil 事务时直接使用该连接；
	// 返回事务时调用方必须 Rollback，并在查询结束后丢弃固定连接。
	BeginSQLQuery(ctx context.Context, conn *sql.Conn, schema string, rules ...*api.AuditRole) (*sql.Tx, error)
}
