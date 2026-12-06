# 全数据源审核规则名称与配置清理

日期：2026-12-05（Asia/Shanghai）。范围为 MySQL、PostgreSQL、MongoDB、Redis、Doris 的现有规则页面、规则元数据及发现的无效配置。

> 此次删除范围已按用户要求纠正：9 项有业务意义的规则补齐实现，仅删除 3 个废弃 OSC 参数。当前状态及参数说明见 [规则补齐与 PostgreSQL 参数说明](rule-completion-and-postgres-parameters.md)。下方保留当时记录。

## 当次规则目录

规则名称统一使用简短中文，编号单独展示；名称、编号和描述均可搜索。普通规则继续使用公共级别选择器，高危操作显示固定 DBA 特批，实际执行约束显示固定约束。没有增加旧名称映射、字段别名或迁移兼容分支。

| 引擎 | 页面条目数 | 说明 |
| --- | --- | --- |
| MySQL | 38 | 当前审核器及执行器实际读取的配置 |
| PostgreSQL | 110 | 84 条目录规则及 26 个控制参数 |
| MongoDB | 23 | 文档、集合、查询、命名与执行限制 |
| Redis | 53 | 命令、键、读写、过期、删除、脚本与管理 |
| Doris | 10 | 4 个专属检查和 6 个实际共用配置 |

总目录为 228 个不同条目。MySQL 和 Doris 复用 6 个条目，因此分引擎数量之和大于总目录。各引擎分类及计数以实际适用规则为准。

中文和英文规则文案在原语言资源中直接维护为 name/desc；PostgreSQL 目录直接修改共享 JSON 中的展示名称。页面不再按新旧名称回退。MongoDB 公开规则清单的名称、描述同步调整。

## 修正内容

- LIMIT 开关实际控制 UPDATE、DELETE 是否允许使用 LIMIT，原中文“必须携带 LIMIT”与实现相反，现已修正。
- 插入列清单规则检查显式列清单，不会代替数据库校验字段是否存在；FLOAT/DOUBLE 检查也不会自动转换为 DECIMAL。
- 默认值、自增初始值、字符长度、MongoDB 正则与索引等说明按现有实现明确范围，删除过于绝对的性能结论。
- 数值参数说明补充秒、毫秒、字节、KiB、默认值或零值语义。work_mem 不再被描述为整条查询的总内存上限。
- MaxAffectRows、MaxDDLAffectRows、MongoMaxAffectRows 为执行约束，不再展示可降级的普通规则下拉；事务开关明确显示为执行设置。
- Doris 的桶数及副本数默认显示“提示”，聚合模型默认显示“观察”，与实际规则注册表一致。Doris OBSERVE 发现原先被映射为 WARN，现已修正，并保留记录中更高的严重级别。
- Doris 不再展示其审核路径未消费的 MySQL 命名、字段、索引等规则。

## 删除的无效字段

下列 12 个字段没有实际审核或执行消费者，已从页面、语言资源、两端规则模型及转换中删除，没有保留替代读取路径：

DDLCheckColumnNullable、DDLPrimaryKeyMust、DDLEnableAutoIncrement、DDLEnableAcrossDBRename、DDLEnableNullIndexName、DDLMaxKey、DMLAllowInsertNull、DDLImplicitTypeConversion、DMLSelect、IsOSC、OscSize、OSCExpr。

旧 IsOSC/OscSize/OSCExpr 并不控制现有在线变更；现有 gh-ost 路径通过 General.GhOstPath/OscMinRows 配置。仅验证旧空操作不崩溃的测试已随无效字段删除。有效审核、特批和执行状态相关测试保留。

## 验证

- 引擎 `go test ./...` 通过。
- 主程序 `go test ./src/... ./cmd/...` 通过。
- 前端规则专项 4 个文件、38 项通过；类型检查与 release 构建通过。
- 增补 Doris error/warn/observe/default 的实际检查路径断言，以及观察结果不覆盖高严重级别的断言；现有默认级别护栏同步检查 Doris 前后端一致性。

## 真实专项复验及本地部署

本地主程序、审核引擎和内嵌前端已于 2026-12-05 23:19 更新并确认健康。更新前保存二进制、前端和元数据库备份；原有 9 个数据源保留。

真实 Doris 专项通过公共引擎审核接口验证以下结果，未执行建表或写入：

| 配置 | DorisKeyModel 动作 | 对应审核记录级别 |
| --- | --- | --- |
| 默认 | OBSERVE | 3 |
| error | DENY | 1 |
| warn | WARN | 2 |
| observe | OBSERVE | 3 |
| 关闭 | 不产生该规则发现 | 0 |

公共 DBA 特批记录独立返回，不受上述普通规则级别影响。PostgreSQL 再次通过平台保存并回读 error/warn/observe/关闭配置，经真实审核分别返回 DENY/WARN/OBSERVE/ALLOW，每次均含 84 个规则编号；复验结束恢复原配置。

实际服务返回的两个前端资源与新 release 产物逐字节一致，已确认包含五种引擎的新中文名称。验收记录位于忽略目录 tmp_probe/local-development/all-engine-rule-verification.json 和 postgres-platform-verification.json，不包含在代码提交中。

本轮没有重复所有数据源完整真实功能测试。此前全量前端测试中的 11 项首页 Pinia 初始化失败不在此次规则改动范围内。
