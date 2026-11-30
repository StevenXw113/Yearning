package dbengine

import (
	"context"
	"errors"
	"fmt"

	"Yearning-go/src/model"

	"engine/api"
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
		SupportsDDL:    true,
		GlobalRowLimit: true,
		Retry:          RetryByEvidence,
		Query:          FlavorSQL,
	}
}

// ValidateConnection SQL 系数据源不使用 connection 命名空间：地址只来自 ip/port。
func (postgresqlEngine) ValidateConnection(src *model.CoreDataSource) error {
	if src == nil {
		return errors.New("数据源为空")
	}
	if src.Connection != nil {
		return errors.New("该数据源类型不支持 connection 配置")
	}
	return nil
}

// TestConnection 用明文口令探活连接（PostgreSQL 走 pgx 驱动）。
func (postgresqlEngine) TestConnection(_ context.Context, src *model.CoreDataSource, password string) error {
	if src == nil {
		return errors.New("数据源为空")
	}
	db, err := model.NewDBSub(model.DSN{
		Username: src.Username,
		Password: password,
		Host:     src.IP,
		Port:     src.Port,
		CA:       src.CAFile,
		Cert:     src.Cert,
		Key:      src.KeyFile,
		DBType:   model.DBTypePostgreSQL,
	})
	if err != nil {
		return err
	}
	d, err := db.DB()
	if err != nil {
		return err
	}
	return d.Close()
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
func (e postgresqlEngine) ListDatabases(_ context.Context, src *model.CoreDataSource, hideExcluded bool) ([]string, error) {
	db, err := sqlConnect(src, model.DBTypePostgreSQL)
	if err != nil {
		return nil, err
	}
	defer model.Close(db)
	query := `SELECT schema_name FROM information_schema.schemata
		WHERE schema_name NOT LIKE 'pg_%' AND schema_name <> 'information_schema'`
	args := []interface{}{}
	if hideExcluded {
		excluded := excludeDbList(src)
		if len(excluded) > 0 {
			query += ` AND schema_name NOT IN (` + placeholders(len(excluded)) + `)`
			args = toAny(excluded)
		}
	}
	query += ` ORDER BY schema_name`
	return queryStrings(db, query, args...)
}

// ListCollections 列出 schema 下的表。
func (e postgresqlEngine) ListCollections(_ context.Context, src *model.CoreDataSource, schema string) ([]string, error) {
	if !IsValidIdentifier(schema) {
		return nil, errors.New("invalid database name")
	}
	db, err := sqlConnect(src, model.DBTypePostgreSQL)
	if err != nil {
		return nil, err
	}
	defer model.Close(db)
	return queryStrings(db, `SELECT table_name FROM information_schema.tables
		WHERE table_schema = ? AND table_type = 'BASE TABLE' ORDER BY table_name`, schema)
}

// QueryTreeDatabases 查询页左树的「库」层节点。
func (e postgresqlEngine) QueryTreeDatabases(ctx context.Context, src *model.CoreDataSource) ([]map[string]any, error) {
	names, err := e.ListDatabases(ctx, src, true)
	if err != nil {
		return nil, err
	}
	return treeNodes(names, "Schema", false, e.DBType()), nil
}

// QueryTreeCollections 查询页左树的「表」层节点：key 是裸表名，
// 前端按 PostgreSQL 语义加双引号（见 front/src/views/query/tree.vue）。
func (e postgresqlEngine) QueryTreeCollections(ctx context.Context, src *model.CoreDataSource, schema string) ([]map[string]any, error) {
	names, err := e.ListCollections(ctx, src, schema)
	if err != nil {
		return nil, err
	}
	return treeNodes(names, "Table", true, e.DBType()), nil
}

// TableFields 列出表字段详情：information_schema.columns + 主键判定。
func (e postgresqlEngine) TableFields(_ context.Context, src *model.CoreDataSource, schema, table string) ([]FieldInfo, error) {
	if !IsValidIdentifier(schema) || !IsValidIdentifier(table) {
		return nil, errors.New("invalid database or table name")
	}
	db, err := sqlConnect(src, model.DBTypePostgreSQL)
	if err != nil {
		return nil, err
	}
	defer model.Close(db)
	var rows []FieldInfo
	if err := db.Raw(`SELECT column_name AS "Field", data_type AS "Type", is_nullable AS "Null", COALESCE(column_default, '') AS "Default"
		FROM information_schema.columns WHERE table_schema = ? AND table_name = ? ORDER BY ordinal_position`,
		schema, table).Scan(&rows).Error; err != nil {
		return nil, err
	}
	// 主键列集合：MySQL 的 Field.Key 里标 PRI，这里同样标出主键
	pk := map[string]bool{}
	if pkRows, err := db.Raw(`SELECT kcu.column_name FROM information_schema.key_column_usage kcu
		JOIN information_schema.table_constraints tc ON tc.constraint_name = kcu.constraint_name AND tc.table_schema = kcu.table_schema
		WHERE tc.constraint_type = 'PRIMARY KEY' AND kcu.table_schema = ? AND kcu.table_name = ?`,
		schema, table).Rows(); err == nil {
		defer pkRows.Close()
		for pkRows.Next() {
			var c string
			if pkRows.Scan(&c) == nil {
				pk[c] = true
			}
		}
	}
	for i := range rows {
		if pk[rows[i].Field] {
			rows[i].Key = "PRI"
		}
	}
	return rows, nil
}

// TableIndexes 列出索引行：pg_indexes 的索引名逐条摊平。
func (e postgresqlEngine) TableIndexes(_ context.Context, src *model.CoreDataSource, schema, table string) ([]IndexInfo, error) {
	if !IsValidIdentifier(schema) || !IsValidIdentifier(table) {
		return nil, errors.New("invalid database or table name")
	}
	db, err := sqlConnect(src, model.DBTypePostgreSQL)
	if err != nil {
		return nil, err
	}
	defer model.Close(db)
	var names []string
	if err := db.Raw(`SELECT indexname FROM pg_indexes WHERE schemaname = ? AND tablename = ? ORDER BY indexname`,
		schema, table).Scan(&names).Error; err != nil {
		return nil, err
	}
	out := make([]IndexInfo, 0, len(names))
	for i, name := range names {
		out = append(out, IndexInfo{
			Table:     table,
			IndexName: name,
			Seq:       i + 1,
			IndexType: "PostgreSQL",
		})
	}
	return out, nil
}

// AdvisorTables 列出供 AI 审阅的表结构摘要（只取字段名不取字段值）。
func (e postgresqlEngine) AdvisorTables(_ context.Context, src *model.CoreDataSource, schema string, tables []string) ([]string, error) {
	if !IsValidIdentifier(schema) {
		return nil, errors.New("invalid database name")
	}
	db, err := sqlConnect(src, model.DBTypePostgreSQL)
	if err != nil {
		return nil, err
	}
	defer model.Close(db)
	if len(tables) == 0 {
		all, err := queryStrings(db, `SELECT table_name FROM information_schema.tables
			WHERE table_schema = ? AND table_type = 'BASE TABLE' ORDER BY table_name`, schema)
		if err != nil {
			return nil, err
		}
		tables = all
	}
	out := make([]string, 0, len(tables))
	for _, table := range tables {
		if !IsValidIdentifier(table) {
			return nil, errors.New("invalid table name")
		}
		cols, err := queryStrings(db, `SELECT column_name FROM information_schema.columns
			WHERE table_schema = ? AND table_name = ? ORDER BY ordinal_position`, schema, table)
		if err != nil {
			continue
		}
		out = append(out, fmt.Sprintf("%s(%s)", table, joinComma(cols)))
	}
	return out, nil
}

// Highlight PostgreSQL 暂不补全（information_schema 的 MySQL 写法不适用于 PostgreSQL）。
func (postgresqlEngine) Highlight(*model.CoreDataSource, bool, string) []map[string]string { return nil }

// ValidateChange SQL 不做提交硬保底：解析与审核都由引擎完成。
func (postgresqlEngine) ValidateChange(*model.CoreDataSource, string) error { return nil }

// RequiresDBAApproval SQL 系没有需要 DBA 特批的命令。
func (postgresqlEngine) RequiresDBAApproval(string) (bool, error) { return false, nil }

// SchemaSwitchSQL 会话切库语句：PostgreSQL 的「库」是 schema。
func (postgresqlEngine) SchemaSwitchSQL(schema string) (string, error) {
	if !IsValidIdentifier(schema) {
		return "", errors.New("invalid schema name")
	}
	return fmt.Sprintf(`SET search_path TO "%s"`, EscapePostgreSQLIdentifier(schema)), nil
}

// SQLDriver database/sql 下的驱动名。
func (postgresqlEngine) SQLDriver() string { return "pgx" }
