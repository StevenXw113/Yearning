package factory

import "Yearning-go/src/lib/dbengine"

// 标识符校验与转义由 dbengine 统一提供（数据库方言相关的能力都归它管），
// 这里保留薄封装，避免调用方散落多处引用同一个底层实现。

// IsValidIdentifier 校验库名/表名是否合法，长度遵循 MySQL 64 字符上限。
// 表名/库名无法用占位符参数化，只能先做强校验 + 转义后再拼 SQL。
func IsValidIdentifier(s string) bool { return dbengine.IsValidIdentifier(s) }

// EscapeIdentifier 在标识符进入反引号前把反引号双写，防止闭合反引号逃逸。
func EscapeIdentifier(s string) string { return dbengine.EscapeIdentifier(s) }

// EscapePostgreSQLIdentifier 在标识符进入双引号前把双引号双写（PostgreSQL 用双引号引用标识符）。
func EscapePostgreSQLIdentifier(s string) string { return dbengine.EscapePostgreSQLIdentifier(s) }
