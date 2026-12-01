# SQL 审核规则

状态：现行 SQL 普通规则映射。由项目维护，数据库负责原生语法与执行计划校验。字段名保持现有规则集语义，级别支持 error/warn/observe。

高危操作独立执行 [DBA 特批策略](../docs/engine-refactor/dba-approval.md)；本表中的普通 error 在特批后仍阻断。完整模块与历史证据见[文档导航](../docs/README.md)。

| 规则 | 开关 |
| --- | --- |
| `COLUMN_AUTO_INCREMENT_INITIAL_VALUE` | `DDLEnableAutoincrementInit` |
| `COLUMN_AUTO_INCREMENT_MUST_UNSIGNED` | `DDLEnableAutoincrementUnsigned` |
| `COLUMN_COMMENT` | `DDlCheckColumnComment` |
| `COLUMN_DISALLOW_CHANGE_TYPE` | `DDLAllowColumnType` |
| `COLUMN_DISALLOW_CHANGING_ORDER` | `DDLAllowChangeColumnPosition` |
| `COLUMN_MAXIMUM_CHARACTER_LENGTH` | `DDLMaxCharLength` |
| `COLUMN_REQUIRED` | `MustHaveColumns` |
| `COLUMN_REQUIRE_DEFAULT` | `DDLCheckColumnDefault` |
| `INDEX_KEY_NUMBER_LIMIT` | `DDLMaxKeyParts` |
| `INDEX_PK_TYPE_LIMIT` | `DDLAllowPRINotInt` |
| `NAMING_IDENTIFIER_NO_KEYWORD` | `CheckIdentifier` |
| `NAMING_INDEX_IDX` | `DDLIndexNameSpec` |
| `STATEMENT_DISALLOW_LIMIT` | `DMLAllowLimitSTMT` |
| `STATEMENT_DISALLOW_ORDER_BY` | `DMLOrder` |
| `STATEMENT_INSERT_ROW_LIMIT` | `DMLMaxInsertRows` |
| `STATEMENT_MERGE_ALTER_TABLE` | `DDLAllowMultiAlter` |
| `STATEMENT_WHERE_NO_EQUAL_NULL` | `DMLWhereExprValueIsNull` |
| `STATEMENT_WHERE_REQUIRE_UPDATE_DELETE` | `DMLWhere` |
| `SYSTEM_CHARSET_ALLOWLIST` | `SupportCharset` |
| `SYSTEM_COLLATION_ALLOWLIST` | `SupportCollation` |
| `SYSTEM_VIEW_DISALLOW_CREATE` | `AllowCreateView` |
| `TABLE_COMMENT` | `DDLCheckTableComment` |
| `TABLE_DISALLOW_PARTITION` | `AllowCreatePartition` |
| `TABLE_NO_FOREIGN_KEY` | `DDLEnableForeignKey` |
| `TABLE_REQUIRE_PK` | `DDLEnablePrimaryKey` |
| `STATEMENT_INSERT_MUST_SPECIFY_COLUMN` | `DMLInsertColumns / DMLInsertMustExplicitly` |
| `NAMING_TABLE` | `DDLTablePrefix / MaxTableNameLen` |
| `COLUMN_TYPE_DISALLOW_LIST` | `AllowSpecialType / DDLCheckFloatDouble` |

DMLInsertColumns / DMLInsertMustExplicitly 共用显式列名策略；表名前缀与最大长度共用命名策略。STATEMENT_MERGE_ALTER_TABLE 在整单范围检查。PostgreSQL 不适用 MySQL 专属 AUTO_INCREMENT、UNSIGNED、UPDATE LIMIT 等语法。
