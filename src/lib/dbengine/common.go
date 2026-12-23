package dbengine

import (
	"slices"

	"Yearning-go/src/lib/vars"
	"Yearning-go/src/model"

	"engine/api"
	"engine/ruleset"
	"gorm.io/gorm"
)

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
	slices.Sort(out)
	return out
}

// DMLTypes excludes read-only engines even for administrators with all source IDs.
func DMLTypes() []int {
	var out []int
	for _, d := range api.Engines() {
		if d.Execute && slices.Contains(d.ChangeTypes, int32(vars.DML)) {
			out = append(out, d.DBType)
		}
	}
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
   WHEN ? THEN CASE
    WHEN JSON_UNQUOTE(JSON_EXTRACT(connection, '$.kind')) = 'hbase'
    THEN JSON_UNQUOTE(JSON_EXTRACT(connection, '$.hbase.address')) END
   ELSE ip END LIKE ?`, model.DBTypeMongoDB, model.DBTypeRedis, model.DBTypePostgreSQL, model.DBTypeHBase, "%"+text+"%")
	}
}

// RuleSnapshot 返回该引擎在执行记录里留存的规则契约版本与规则快照。
// 只有拥有独立规则命名空间的引擎（PostgreSQL / MongoDB / Redis / HBase）才有快照；
// SQL 家族的规则在顶层，没有可单独留存的命名空间。
func RuleSnapshot(e interface{ RuleDialect() ruleset.Dialect }, role *api.AuditRole) (int, any) {
	if role == nil {
		return 0, nil
	}
	switch e.RuleDialect() {
	case ruleset.DialectHBase:
		return 1, role.HBaseRules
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
