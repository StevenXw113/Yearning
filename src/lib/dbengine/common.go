package dbengine

import (
	"fmt"
	"strings"

	"Yearning-go/src/model"

	"engine/api"
	"engine/ruleset"
	"gorm.io/gorm"
)

// excludeDbList 解析数据源的排除库列表（逗号分隔，容忍空白）。
// 语义：这些库在「隐藏排除库」开启时不出现在库/表列表里。
func excludeDbList(src *model.CoreDataSource) []string {
	if src == nil {
		return nil
	}
	out := make([]string, 0, 4)
	for _, v := range strings.Split(src.ExcludeDbList, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// excludedSchemas 返回需要从库列表里剔除的名字：系统库 + （按需）用户排除库。
func excludedSchemas(sysSchemas []string, src *model.CoreDataSource, hideExcluded bool) []string {
	out := append([]string(nil), sysSchemas...)
	if hideExcluded {
		out = append(out, excludeDbList(src)...)
	}
	return out
}

// treeNodes 生成前端左树节点：meta/isLeaf/db_type 决定层级语义。
// key 与 title 同名（集合/表名本身），供前端右键生成对应语句。
func treeNodes(names []string, meta string, isLeaf bool, dbType int) []map[string]any {
	out := make([]map[string]any, 0, len(names))
	for _, n := range names {
		out = append(out, map[string]any{
			"title": n, "key": n, "meta": meta, "isLeaf": isLeaf, "db_type": dbType,
		})
	}
	return out
}

// sqlTreeNodes 生成 SQL 家族（MySQL / Doris）的左树节点。
// 表节点的 key 带库名前缀（`db`.`table`），前端右键据此生成
// `select * from `db`.`table“（见 front/src/views/query/tree.vue）。
func sqlTreeNodes(names []string, db, meta string, isLeaf bool, dbType int) []map[string]any {
	out := make([]map[string]any, 0, len(names))
	for _, n := range names {
		key := n
		if meta == "Table" {
			key = fmt.Sprintf("`%s`.`%s`", db, n)
		}
		out = append(out, map[string]any{
			"title": n, "key": key, "meta": meta, "isLeaf": isLeaf, "db_type": dbType,
		})
	}
	return out
}

// joinComma 把名字列表拼成逗号分隔的摘要（AI 审阅用的结构描述）。
func joinComma(names []string) string { return strings.Join(names, ", ") }

// DDLTypes 返回进入「DDL 工单」入口的数据源类型编号（升序）。
// 数据源列表页按 db_type 过滤，这里的集合来自引擎能力（Policy.SupportsDDL），
// 不再在 handler 里硬编码某个类型编号。
func DDLTypes() []int {
	out := make([]int, 0, len(registry))
	for dbType, e := range registry {
		if e.Policy().SupportsDDL {
			out = append(out, dbType)
		}
	}
	sortInts(out)
	return out
}

// SourceAddressFilter searches each engine's persisted address representation.
// Typed connections never fall back to an unrelated legacy IP.
func SourceAddressFilter(text string) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		if text == "" {
			return db
		}
		return db.Where(`CASE db_type
   WHEN ? THEN CASE
    WHEN JSON_UNQUOTE(JSON_EXTRACT(connection, '$.kind')) = 'mongodb'
    THEN JSON_UNQUOTE(JSON_EXTRACT(connection, '$.mongodb.address')) END
   WHEN ? THEN CASE
    WHEN JSON_UNQUOTE(JSON_EXTRACT(connection, '$.kind')) = 'redis'
    THEN JSON_UNQUOTE(JSON_EXTRACT(connection, '$.redis.address')) END
   WHEN ? THEN CASE
    WHEN JSON_UNQUOTE(JSON_EXTRACT(connection, '$.kind')) = 'postgres'
    THEN JSON_UNQUOTE(JSON_EXTRACT(connection, '$.postgres.address')) END
   ELSE ip END LIKE ?`, model.DBTypeMongoDB, model.DBTypeRedis, model.DBTypePostgreSQL, "%"+text+"%")
	}
}

// sortInts 原地按升序排 int 切片（registry 是 map，遍历顺序不稳定）。
func sortInts(v []int) {
	for i := 1; i < len(v); i++ {
		for j := i; j > 0 && v[j-1] > v[j]; j-- {
			v[j-1], v[j] = v[j], v[j-1]
		}
	}
}

// RuleSnapshot 返回该引擎在执行记录里留存的规则契约版本与规则快照。
// 只有拥有独立规则命名空间的引擎（PostgreSQL / MongoDB / Redis）才有快照；
// SQL 家族的规则在顶层，没有可单独留存的命名空间。
func RuleSnapshot(e Engine, role *api.AuditRole) (int, any) {
	if role == nil {
		return 0, nil
	}
	switch e.RuleDialect() {
	case ruleset.DialectPostgres:
		return 1, role.PostgresRules
	case ruleset.DialectMongoDB:
		return 1, role.MongoRules
	case ruleset.DialectRedis:
		return 1, role.RedisRules
	default:
		return 0, nil
	}
}
