# SQL 通用审核规则

本目录维护删除表、删除库和 TRUNCATE 策略，与 `internal/sqlcheck` 的方言策略共同生成审核结果。语法检查由目标 MySQL / PostgreSQL 服务负责。

删除表和库的存量字段 `DDLEnableDropTable`、`DDLEnableDropDatabase` 为允许开关，值为 false 时检查；`DDLForbidTruncate` 为 true 时检查。管理页面统一以开启检查展示。命中时按对应字段的 `RuleLevel` 确定级别。

新增规则实现 `Rule` 的 `Name`、`Check`，并在 `init` 中 `Register`。实现 `Describable` 的 `Switches` 和 `Desc` 后，生成的清单会包含开关与说明。规则只读取 `Config` 与 `Context`，不连接数据库、不执行 SQL。

新增开关需同步更新 `engine/api.AuditRole`、主程序 `src/engine` 的规则结构与转换、`internal/server/check.go` 的配置构造、前端规则表及说明。级别使用 error/warn/observe，未知级别按 error 处理。

验证需覆盖命中、放行、字符串/注释和方言差异。在 `engine/` 目录更新清单：`UPDATE_SELF_RULES_MANIFEST=1 go test ./internal/archguard -run TestSelfRulesManifest`（POSIX shell）。Windows 更新命令见[文档维护规范](../../../docs/DOCUMENTATION.md)。当前 SQL 方言策略见 [RULES.md](../../RULES.md)，其他规则见 [SELF_RULES.md](../../SELF_RULES.md)。
