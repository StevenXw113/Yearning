package dbengine

import (
	"context"
	"errors"
	"fmt"

	"Yearning-go/src/model"

	"engine/api"
	"engine/dba"
	"engine/postgresconn"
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
func (postgresqlEngine) TestConnection(ctx context.Context, src *model.CoreDataSource, password string) error {
	if src == nil {
		return errors.New("数据源为空")
	}
	db, err := src.ConnectPostgreSQLWith(ctx, password, "")
	if err != nil {
		return err
	}
	return db.Close()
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
	db, err := src.PostgreSQLGorm(ctx, "")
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
func (e postgresqlEngine) ListCollections(ctx context.Context, src *model.CoreDataSource, schema string) ([]string, error) {
	if !IsValidIdentifier(schema) {
		return nil, errors.New("invalid database name")
	}
	db, err := src.PostgreSQLGorm(ctx, "")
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

// TableFields 从 pg_catalog 读取字段类型、默认值、注释和主键。
func (e postgresqlEngine) TableFields(ctx context.Context, src *model.CoreDataSource, schema, table string) ([]FieldInfo, error) {
	if !IsValidIdentifier(schema) || !IsValidIdentifier(table) {
		return nil, errors.New("invalid database or table name")
	}
	db, err := src.PostgreSQLGorm(ctx, "")
	if err != nil {
		return nil, err
	}
	defer model.Close(db)
	var rows []FieldInfo
	err = db.Raw(`SELECT a.attname AS "Field", format_type(a.atttypid,a.atttypmod) AS "Type",
 CASE WHEN a.attnotnull THEN 'NO' ELSE 'YES' END AS "Null",
 CASE WHEN a.attidentity <> '' THEN 'auto_increment' WHEN a.attgenerated <> '' THEN 'generated' ELSE '' END AS "Extra",
 pg_get_expr(d.adbin,d.adrelid) AS "Default", COALESCE(col_description(t.oid,a.attnum),'') AS "Comment",
 CASE WHEN EXISTS(SELECT 1 FROM pg_index i WHERE i.indrelid=t.oid AND i.indisprimary AND a.attnum=ANY(i.indkey)) THEN 'PRI' ELSE '' END AS "Key"
 FROM pg_class t JOIN pg_namespace n ON n.oid=t.relnamespace JOIN pg_attribute a ON a.attrelid=t.oid
 LEFT JOIN pg_attrdef d ON d.adrelid=t.oid AND d.adnum=a.attnum
 WHERE n.nspname=? AND t.relname=? AND a.attnum>0 AND NOT a.attisdropped ORDER BY a.attnum`, schema, table).Scan(&rows).Error
	return rows, err
}

// TableIndexes 按索引键顺序读取列或表达式、唯一性和索引类型。
func (e postgresqlEngine) TableIndexes(ctx context.Context, src *model.CoreDataSource, schema, table string) ([]IndexInfo, error) {
	if !IsValidIdentifier(schema) || !IsValidIdentifier(table) {
		return nil, errors.New("invalid database or table name")
	}
	db, err := src.PostgreSQLGorm(ctx, "")
	if err != nil {
		return nil, err
	}
	defer model.Close(db)
	var indexes []IndexInfo
	err = db.Raw(`SELECT t.relname AS "Table", CASE WHEN i.indisunique THEN 0 ELSE 1 END AS "Non_unique",
 ix.relname AS "Key_name", k.seq AS "Seq_in_index", pg_get_indexdef(i.indexrelid,k.seq,true) AS "Column_name", am.amname AS "Index_type"
 FROM pg_index i JOIN pg_class t ON t.oid=i.indrelid JOIN pg_namespace n ON n.oid=t.relnamespace
 JOIN pg_class ix ON ix.oid=i.indexrelid JOIN pg_am am ON am.oid=ix.relam
 CROSS JOIN LATERAL generate_series(1,i.indnkeyatts) AS k(seq)
 WHERE n.nspname=? AND t.relname=? ORDER BY ix.relname,k.seq`, schema, table).Scan(&indexes).Error
	return indexes, err
}

// AdvisorTables 列出供 AI 审阅的表结构摘要（只取字段名不取字段值）。
func (e postgresqlEngine) AdvisorTables(ctx context.Context, src *model.CoreDataSource, schema string, tables []string) ([]string, error) {
	if !IsValidIdentifier(schema) {
		return nil, errors.New("invalid database name")
	}
	db, err := src.PostgreSQLGorm(ctx, "")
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
			return nil, err
		}
		out = append(out, fmt.Sprintf("%s(%s)", table, joinComma(cols)))
	}
	return out, nil
}

// Highlight provides quoted identifiers from PostgreSQL's own catalog.
func (e postgresqlEngine) Highlight(src *model.CoreDataSource, isField bool, schema string) []map[string]string {
	ctx, cancel := context.WithTimeout(context.Background(), model.PostgreSQLTimeout)
	defer cancel()
	db, err := src.PostgreSQLGorm(ctx, "")
	if err != nil {
		return nil
	}
	defer model.Close(db)
	query := `SELECT table_name FROM information_schema.tables WHERE table_schema=? ORDER BY table_name`
	if isField {
		query = `SELECT DISTINCT column_name FROM information_schema.columns WHERE table_schema=? ORDER BY column_name`
	}
	names, err := queryStrings(db, query, schema)
	if err != nil {
		return nil
	}
	out := make([]map[string]string, 0, len(names))
	meta := "Table"
	if isField {
		meta = "Fields"
	}
	for _, name := range names {
		out = append(out, map[string]string{"vl": `"` + EscapePostgreSQLIdentifier(name) + `"`, "meta": meta})
	}
	return out
}

// ValidateChange delegates PostgreSQL policy and native semantic review to the engine.
func (postgresqlEngine) ValidateChange(_ *model.CoreDataSource, text string) error {
	return postgresconn.CheckSubmission(text)
}

func (postgresqlEngine) RequiresDBAApproval(command string) (bool, error) {
	requirement, err := dba.Check("postgres", command)
	return requirement.Required, err
}

// SchemaSwitchSQL 会话切库语句：PostgreSQL 的「库」是 schema。
func (postgresqlEngine) SchemaSwitchSQL(schema string) (string, error) {
	if !IsValidIdentifier(schema) {
		return "", errors.New("invalid schema name")
	}
	return fmt.Sprintf(`SET search_path TO "%s"`, EscapePostgreSQLIdentifier(schema)), nil
}

// SQLDriver database/sql 下的驱动名。
func (postgresqlEngine) SQLDriver() string { return "pgx" }
