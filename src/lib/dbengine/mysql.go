package dbengine

import (
	"context"
	"errors"

	"Yearning-go/src/model"

	"engine/api"
	"engine/dba"
	"engine/ruleset"
)

// dbTypeMySQL MySQL 的数据源类型编号（0 是历史默认值）。
const dbTypeMySQL = 0

func init() {
	register(dbTypeMySQL, sqlEngine{
		kind:       "mysql",
		dbType:     dbTypeMySQL,
		dialect:    ruleset.DialectMySQL,
		sysSchemas: []string{"information_schema", "mysql", "performance_schema", "sys"},
		policy: Policy{
			SupportsDDL:        true,
			OnlineSchemaChange: true,
			GlobalRowLimit:     true,
			Retry:              RetryByEvidence,
			Query:              FlavorSQL,
		},
	})
}

// sqlEngine 是走 information_schema / SHOW 语句的 MySQL 系方言引擎（MySQL / Doris），
// 差异只有 kind、db_type、规则集方言、系统库列表与行为策略。
type sqlEngine struct {
	kind       string
	dbType     int
	dialect    ruleset.Dialect
	sysSchemas []string
	policy     Policy
}

func (e sqlEngine) Kind() string { return e.kind }

func (e sqlEngine) DBType() int { return e.dbType }

func (e sqlEngine) Policy() Policy { return e.policy }

// ValidateConnection SQL 系数据源不使用 connection 命名空间：地址只来自 ip/port。
func (e sqlEngine) ValidateConnection(src *model.CoreDataSource) error {
	if src == nil {
		return errors.New("数据源为空")
	}
	if src.Connection != nil {
		return errors.New("该数据源类型不支持 connection 配置")
	}
	return nil
}

// TestConnection 用明文口令探活连接（mysql / doris 走 mysql 协议）。
func (e sqlEngine) TestConnection(ctx context.Context, src *model.CoreDataSource, password string) error {
	_, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceTest}, &password)
	return err
}

func (e sqlEngine) RuleDialect() ruleset.Dialect { return e.dialect }

func (e sqlEngine) SupportsRuleDefinition() bool { return false }

func (e sqlEngine) ValidateRuleDefinition(ruleset.Definition) error {
	return errors.New("该数据源类型不支持规则集定义")
}

func (e sqlEngine) DefinitionToRole(ruleset.Definition) (*api.AuditRole, error) {
	return nil, errors.New("该数据源类型不支持规则集定义")
}

func (e sqlEngine) RoleToDefinition(*api.AuditRole) (*ruleset.Definition, error) {
	return nil, errors.New("该数据源类型不支持规则集定义")
}

// ListDatabases 列出库：系统库始终剔除，用户配置的排除库列表按 hideExcluded 剔除。
func (e sqlEngine) ListDatabases(ctx context.Context, src *model.CoreDataSource, hideExcluded bool) ([]string, error) {
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceDatabases, HideExcluded: hideExcluded}, nil)
	if err != nil {
		return nil, err
	}
	return rep.Names, nil
}

// ListCollections 列出库下的表（SHOW TABLES 与 MySQL 行为一致，含视图）。
func (e sqlEngine) ListCollections(ctx context.Context, src *model.CoreDataSource, db string) ([]string, error) {
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceCollections, Database: db}, nil)
	if err != nil {
		return nil, err
	}
	return rep.Names, nil
}

// QueryTreeDatabases 查询页左树的「库」层节点。
func (e sqlEngine) QueryTreeDatabases(ctx context.Context, src *model.CoreDataSource) ([]map[string]any, error) {
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceTreeDatabases}, nil)
	if err != nil {
		return nil, err
	}
	return rep.Nodes, nil
}

// QueryTreeCollections 查询页左树的「表」层节点：key 带库名前缀，
// 前端据此生成 `select * from `db`.`table“（见 front/src/views/query/tree.vue）。
func (e sqlEngine) QueryTreeCollections(ctx context.Context, src *model.CoreDataSource, db string) ([]map[string]any, error) {
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceTreeCollections, Database: db}, nil)
	if err != nil {
		return nil, err
	}
	return rep.Nodes, nil
}

// TableFields 列出表字段详情（前端「表结构」契约）。
func (e sqlEngine) TableFields(ctx context.Context, src *model.CoreDataSource, db, table string) ([]FieldInfo, error) {
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceFields, Database: db, Object: table}, nil)
	if err != nil {
		return nil, err
	}
	return rep.Fields, nil
}

// TableIndexes 列出索引行（前端「索引」契约，一个索引多行）。
func (e sqlEngine) TableIndexes(ctx context.Context, src *model.CoreDataSource, db, table string) ([]IndexInfo, error) {
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceIndexes, Database: db, Object: table}, nil)
	if err != nil {
		return nil, err
	}
	return rep.Indexes, nil
}

// AdvisorTables 列出供 AI 审阅的表结构（SHOW CREATE TABLE），只取结构不取业务数据。
func (e sqlEngine) AdvisorTables(ctx context.Context, src *model.CoreDataSource, db string, tables []string) ([]string, error) {
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceAdvisor, Database: db, Tables: tables}, nil)
	if err != nil {
		return nil, err
	}
	return rep.Names, nil
}

// Highlight SQL 补全：isField 时给当前库的表 + 字段，否则给库列表（排除 ExcludeDbList）。
func (e sqlEngine) Highlight(src *model.CoreDataSource, isField bool, db string) []map[string]string {
	ctx := context.Background()
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceHighlight, Database: db, IsField: isField}, nil)
	if err != nil {
		return nil
	}
	return rep.Suggestions
}

// ValidateChange 只校验 SQL 类型边界，原生语义和规则由引擎审核。
func (e sqlEngine) ValidateChange(_ *model.CoreDataSource, text string, orderType int) error {
	return dba.ValidateSQLOrderType(e.Kind(), text, orderType)
}

func (e sqlEngine) RequiresDBAApproval(command string) (bool, error) {
	requirement, err := dba.Check(e.Kind(), command)
	return requirement.Required, err
}
