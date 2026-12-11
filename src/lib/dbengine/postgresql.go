package dbengine

import (
	"Yearning-go/src/model"
	"context"
	"errors"

	"engine/api"
	"engine/dba"
	"engine/ruleset"
)

func init() {
	register(model.DBTypePostgreSQL, postgresqlEngine{})
}

// postgresqlEngine 是 PostgreSQL 的引擎实现。
// 与 MySQL 系的差异：元数据走 information_schema（无 SHOW 语句）、
// 切库用 SET search_path、驱动是 pgx、规则集方言是 postgres。
type postgresqlEngine struct{}

func (postgresqlEngine) Kind() string { return "postgres" }

func (postgresqlEngine) DBType() int { return model.DBTypePostgreSQL }

func (postgresqlEngine) Policy() Policy {
	return Policy{
		ApprovalBinding: true,
		SupportsDDL:     true,
		GlobalRowLimit:  true,
		Retry:           RetryByEvidence,
		Query:           FlavorSQL,
	}
}

// ValidateConnection PostgreSQL 只接受独立的连接配置。
func (postgresqlEngine) ValidateConnection(src *model.CoreDataSource) error {
	if src == nil {
		return errors.New("数据源为空")
	}
	return src.Connection.Validate("postgres")
}

// TestConnection 用明文口令探活连接（PostgreSQL 走 pgx 驱动）。
func (e postgresqlEngine) TestConnection(ctx context.Context, src *model.CoreDataSource, password string) error {
	_, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceTest}, &password)
	return err
}

func (postgresqlEngine) RuleDialect() ruleset.Dialect { return ruleset.DialectPostgres }

func (postgresqlEngine) SupportsRuleDefinition() bool { return false }

func (postgresqlEngine) ValidateRuleDefinition(ruleset.Definition) error {
	return errors.New("该数据源类型不支持规则集定义")
}

func (postgresqlEngine) DefinitionToRole(ruleset.Definition) (*api.AuditRole, error) {
	return nil, errors.New("该数据源类型不支持规则集定义")
}

func (postgresqlEngine) RoleToDefinition(*api.AuditRole) (*ruleset.Definition, error) {
	return nil, errors.New("该数据源类型不支持规则集定义")
}

// ListDatabases 列出 schema（PostgreSQL 的「库」）：系统 schema 始终剔除，
// 用户配置的排除库列表按 hideExcluded 剔除。
func (e postgresqlEngine) ListDatabases(ctx context.Context, src *model.CoreDataSource, hideExcluded bool) ([]string, error) {
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceDatabases, HideExcluded: hideExcluded}, nil)
	if err != nil {
		return nil, err
	}
	return rep.Names, nil
}

// ListCollections 列出 schema 下的表。
func (e postgresqlEngine) ListCollections(ctx context.Context, src *model.CoreDataSource, db string) ([]string, error) {
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceCollections, Database: db}, nil)
	if err != nil {
		return nil, err
	}
	return rep.Names, nil
}

// QueryTreeDatabases 查询页左树的「库」层节点。
func (e postgresqlEngine) QueryTreeDatabases(ctx context.Context, src *model.CoreDataSource) ([]map[string]any, error) {
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceTreeDatabases}, nil)
	if err != nil {
		return nil, err
	}
	return rep.Nodes, nil
}

// QueryTreeCollections 查询页左树的「表」层节点：key 是裸表名，
// 前端按 PostgreSQL 语义加双引号（见 front/src/views/query/tree.vue）。
func (e postgresqlEngine) QueryTreeCollections(ctx context.Context, src *model.CoreDataSource, db string) ([]map[string]any, error) {
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceTreeCollections, Database: db}, nil)
	if err != nil {
		return nil, err
	}
	return rep.Nodes, nil
}

// TableFields 从 pg_catalog 读取字段类型、默认值、注释和主键。
func (e postgresqlEngine) TableFields(ctx context.Context, src *model.CoreDataSource, db, table string) ([]FieldInfo, error) {
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceFields, Database: db, Object: table}, nil)
	if err != nil {
		return nil, err
	}
	return rep.Fields, nil
}

// TableIndexes 按索引键顺序读取列或表达式、唯一性和索引类型。
func (e postgresqlEngine) TableIndexes(ctx context.Context, src *model.CoreDataSource, db, table string) ([]IndexInfo, error) {
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceIndexes, Database: db, Object: table}, nil)
	if err != nil {
		return nil, err
	}
	return rep.Indexes, nil
}

// AdvisorTables 列出供 AI 审阅的表结构摘要（只取字段名不取字段值）。
func (e postgresqlEngine) AdvisorTables(ctx context.Context, src *model.CoreDataSource, db string, tables []string) ([]string, error) {
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceAdvisor, Database: db, Tables: tables}, nil)
	if err != nil {
		return nil, err
	}
	return rep.Names, nil
}

// Highlight provides quoted identifiers from PostgreSQL's own catalog.
func (e postgresqlEngine) Highlight(src *model.CoreDataSource, isField bool, db string) []map[string]string {
	ctx := context.Background()
	rep, err := sourceCall(ctx, src, api.SourceRequest{Operation: api.SourceHighlight, Database: db, IsField: isField}, nil)
	if err != nil {
		return nil
	}
	return rep.Suggestions
}

// ValidateChange rejects type mismatches and credentials before persistence.
func (postgresqlEngine) ValidateChange(_ *model.CoreDataSource, text string, orderType int) error {
	if err := dba.ValidateSQLOrderType("postgres", text, orderType); err != nil {
		return err
	}
	return dba.CheckPostgresSubmission(text)
}

func (postgresqlEngine) RequiresDBAApproval(command string) (bool, error) {
	requirement, err := dba.Check("postgres", command)
	return requirement.Required, err
}
