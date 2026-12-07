package dbengine

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"Yearning-go/src/lib/enc"
	"Yearning-go/src/model"

	"engine/api"
	"engine/dba"
	"engine/ruleset"
	"gorm.io/gorm"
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
			Retry:              RetryByRemainingSQL,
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
func (e sqlEngine) TestConnection(_ context.Context, src *model.CoreDataSource, password string) error {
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
		DBType:   e.dbType,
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
func (e sqlEngine) ListDatabases(_ context.Context, src *model.CoreDataSource, hideExcluded bool) ([]string, error) {
	db, err := sqlConnect(src, e.dbType)
	if err != nil {
		return nil, err
	}
	defer model.Close(db)
	excluded := excludedSchemas(e.sysSchemas, src, hideExcluded)
	return queryStrings(db, `SELECT SCHEMA_NAME FROM information_schema.schemata
		WHERE SCHEMA_NAME NOT IN (`+placeholders(len(excluded))+`)
		ORDER BY SCHEMA_NAME`, toAny(excluded)...)
}

// ListCollections 列出库下的表（SHOW TABLES 与 MySQL 行为一致，含视图）。
func (e sqlEngine) ListCollections(_ context.Context, src *model.CoreDataSource, dbName string) ([]string, error) {
	if !IsValidIdentifier(dbName) {
		return nil, errors.New("invalid database name")
	}
	db, err := sqlConnect(src, e.dbType)
	if err != nil {
		return nil, err
	}
	defer model.Close(db)
	return queryStrings(db, fmt.Sprintf("SHOW TABLES FROM `%s`", EscapeIdentifier(dbName)))
}

// QueryTreeDatabases 查询页左树的「库」层节点。
func (e sqlEngine) QueryTreeDatabases(ctx context.Context, src *model.CoreDataSource) ([]map[string]any, error) {
	names, err := e.ListDatabases(ctx, src, true)
	if err != nil {
		return nil, err
	}
	return treeNodes(names, "Schema", false, e.dbType), nil
}

// QueryTreeCollections 查询页左树的「表」层节点：key 带库名前缀，
// 前端据此生成 `select * from `db`.`table“（见 front/src/views/query/tree.vue）。
func (e sqlEngine) QueryTreeCollections(ctx context.Context, src *model.CoreDataSource, dbName string) ([]map[string]any, error) {
	names, err := e.ListCollections(ctx, src, dbName)
	if err != nil {
		return nil, err
	}
	return sqlTreeNodes(names, dbName, "Table", true, e.dbType), nil
}

// TableFields 列出表字段详情（前端「表结构」契约）。
func (e sqlEngine) TableFields(ctx context.Context, src *model.CoreDataSource, dbName, table string) ([]FieldInfo, error) {
	if !IsValidIdentifier(dbName) || !IsValidIdentifier(table) {
		return nil, errors.New("invalid database or table name")
	}
	db, err := sqlConnect(src, e.dbType)
	if err != nil {
		return nil, err
	}
	defer model.Close(db)
	return scanRows[FieldInfo](db.WithContext(ctx), fmt.Sprintf("SHOW FULL FIELDS FROM `%s`.`%s`",
		EscapeIdentifier(dbName), EscapeIdentifier(table)))
}

// TableIndexes 列出索引行（前端「索引」契约，一个索引多行）。
func (e sqlEngine) TableIndexes(ctx context.Context, src *model.CoreDataSource, dbName, table string) ([]IndexInfo, error) {
	if !IsValidIdentifier(dbName) || !IsValidIdentifier(table) {
		return nil, errors.New("invalid database or table name")
	}
	db, err := sqlConnect(src, e.dbType)
	if err != nil {
		return nil, err
	}
	defer model.Close(db)
	return scanRows[IndexInfo](db.WithContext(ctx), fmt.Sprintf("SHOW INDEX FROM `%s`.`%s`",
		EscapeIdentifier(dbName), EscapeIdentifier(table)))
}

// AdvisorTables 列出供 AI 审阅的表结构（SHOW CREATE TABLE），只取结构不取业务数据。
func (e sqlEngine) AdvisorTables(_ context.Context, src *model.CoreDataSource, dbName string, tables []string) ([]string, error) {
	if !IsValidIdentifier(dbName) {
		return nil, errors.New("invalid database name")
	}
	db, err := sqlConnect(src, e.dbType)
	if err != nil {
		return nil, err
	}
	defer model.Close(db)
	out := make([]string, 0, len(tables))
	for _, table := range tables {
		if !IsValidIdentifier(table) {
			return nil, errors.New("invalid table name")
		}
		var result showCreateTable
		query := fmt.Sprintf("SHOW CREATE TABLE `%s`.`%s`", EscapeIdentifier(dbName), EscapeIdentifier(table))
		if err := db.Raw(query).Scan(&result).Error; err != nil {
			return nil, fmt.Errorf("failed to execute query: %v", err)
		}
		out = append(out, result.CreateTable)
	}
	return out, nil
}

// Highlight SQL 补全：isField 时给当前库的表 + 字段，否则给库列表（排除 ExcludeDbList）。
func (e sqlEngine) Highlight(src *model.CoreDataSource, isField bool, dbName string) []map[string]string {
	db, err := sqlConnect(src, e.dbType)
	if err != nil {
		return nil
	}
	defer model.Close(db)
	var list []map[string]string
	if isField {
		if ts, err := queryStrings(db, `SELECT table_name FROM information_schema.tables WHERE table_schema = ? ORDER BY table_name`, dbName); err == nil {
			for _, t := range ts {
				list = append(list, map[string]string{"vl": t, "meta": "Table"})
			}
		}
		if fs, err := queryStrings(db, `SELECT column_name FROM information_schema.columns WHERE table_schema = ? GROUP BY column_name ORDER BY column_name`, dbName); err == nil {
			for _, f := range fs {
				list = append(list, map[string]string{"vl": f, "meta": "Fields"})
			}
		}
		return list
	}
	q, args := schemataQuery(src, e.sysSchemas)
	if ss, err := queryStrings(db, q, args...); err == nil {
		for _, s := range ss {
			list = append(list, map[string]string{"vl": s, "meta": "Schema"})
		}
	}
	return list
}

// ValidateChange SQL 不做提交硬保底：解析与审核都由引擎完成。
func (e sqlEngine) ValidateChange(*model.CoreDataSource, string) error { return nil }

func (e sqlEngine) RequiresDBAApproval(command string) (bool, error) {
	requirement, err := dba.Check(e.Kind(), command)
	return requirement.Required, err
}

// SchemaSwitchSQL 会话切库语句：`use `db“。
func (e sqlEngine) SchemaSwitchSQL(schema string) (string, error) {
	if !IsValidIdentifier(schema) {
		return "", errors.New("invalid schema name")
	}
	return fmt.Sprintf("use `%s`", EscapeIdentifier(schema)), nil
}

// SQLDriver database/sql 下的驱动名。
func (e sqlEngine) SQLDriver() string { return "mysql" }

// sqlConnect 建一条元数据查询用的连接（mysql / doris 走 mysql 协议）。
func sqlConnect(src *model.CoreDataSource, dbType int) (*gorm.DB, error) {
	if src == nil {
		return nil, errors.New("数据源为空")
	}
	password := ""
	if src.Password != "" {
		password = enc.Decrypt(model.C.General.SecretKey, src.Password)
		if password == "" {
			return nil, errors.New("连接失败,数据源口令解密失败！")
		}
	}
	return model.NewDBSub(model.DSN{
		Username: src.Username,
		Password: password,
		Host:     src.IP,
		Port:     src.Port,
		CA:       src.CAFile,
		Cert:     src.Cert,
		Key:      src.KeyFile,
		DBType:   dbType,
	})
}

// queryStrings 执行一条只读查询，把首列扫进 []string。
func queryStrings(db *gorm.DB, sql string, args ...interface{}) ([]string, error) {
	rows, err := db.Raw(sql, args...).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err == nil {
			out = append(out, s)
		}
	}
	return out, nil
}

// scanRows 把一条只读查询的结果按 gorm 列名映射进结构体切片。
func scanRows[T any](db *gorm.DB, sql string, args ...interface{}) ([]T, error) {
	var out []T
	if err := db.Raw(sql, args...).Scan(&out).Error; err != nil {
		return nil, err
	}
	return out, nil
}

// schemataQuery 构造库列表查询，拼进 ExcludeDbList 与系统库的 NOT IN。
func schemataQuery(src *model.CoreDataSource, sys []string) (string, []interface{}) {
	excluded := excludedSchemas(sys, src, true)
	return `SELECT SCHEMA_NAME FROM information_schema.schemata WHERE SCHEMA_NAME NOT IN (` +
		placeholders(len(excluded)) + `) ORDER BY SCHEMA_NAME`, toAny(excluded)
}

// placeholders 生成 n 个 `?`，用逗号连接（给 NOT IN 用）。
func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

func toAny(ss []string) []interface{} {
	out := make([]interface{}, len(ss))
	for i, v := range ss {
		out[i] = v
	}
	return out
}

// showCreateTable SHOW CREATE TABLE 的输出。
type showCreateTable struct {
	CreateTable string `gorm:"column:Create Table"`
}
