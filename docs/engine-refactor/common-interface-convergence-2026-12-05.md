# 公共引擎接口收口

日期：2026-12-05（Asia/Shanghai）。本轮在已有 Doris 接入与查询、元数据适配基础上，继续收口主程序的规则加载、工单执行和数据源筛选入口。

## 已落地

| 入口 | 当前边界 |
| --- | --- |
| 审核、SQL 查询预检、工单执行、OSC 审核 | `calls.DataSourceToAPI` 统一从持久化数据源构造完整请求，调用引擎连接校验，保留 SourceID、connection、认证库及 TLS；非空密文解密失败则停止派发 |
| 规则加载 | `CheckDataSourceRuleSet` 经适配层校验、转换 Definition；删除旧的独立 AuditRole 加载入口 |
| 自动任务 | 复用人工工单的原子抢占、执行、结果持久化与状态收尾，删除独立 MySQL Exec 实现；高危操作仍保留审批链与 DBA 特批 |
| 影响数、在线变更、重试 | 使用 `Policy.GlobalRowLimit`、`OnlineSchemaChange`、`Retry`；未声明执行保护策略的引擎禁止派发和重试 |
| 执行规则快照 | 通过 `dbengine.RuleSnapshot` 选择规则命名空间，通用执行函数不再按 MongoDB/Redis 类型组装快照 |
| DDL 数据源列表与计数 | 共用 `dbengine.DDLTypes` 能力集合 |
| 数据源地址搜索 | `dbengine.SourceAddressFilter` 统一封装地址的持久化字段映射，typed connection 不回退旧 IP |
| 字段与索引结果 | 统一使用 dbengine 类型，common 保留别名；删除无调用方的旧通用 SQL 元数据扫描方法 |

MySQL 保留按剩余 SQL 续跑的策略，并检查 OSC 的结构化执行记录。Doris、PostgreSQL、MongoDB、Redis 在派发前提交 unknown 保护记录，只有已有执行记录均证明 not_started 时才能重试完整命令；执行结果不明仍要求人工核对。

接口统一不改变原生执行语义：Doris 固定会话、MySQL/PostgreSQL 查询事务、MongoDB/Redis 命令执行器各自保留。MongoDB Definition 清单与导入导出、Redis 键详情等专有功能继续使用自身格式；查询权限和审计仍由平台负责。纯静态命令规则预检仅携带 kind，不发送连接凭据。

## 编译与运行状态

- `go build -mod=readonly -o tmp_probe/Yearning-doris.exe .` 成功，`git diff --check` 通过。
- 已将新主程序切换为本地运行版本 `tmp_probe/Yearning-dev.exe`；SHA256 为 `3A4A93D79B9260DEC64CD340D87D3D867B050C6E71E4AA24DA13FF873EA894F8`。
- 开发启动器在切换时完成元数据库备份，启动前读取到原有 7 个数据源；配置和数据源登记保留。
- 2026-12-05 13:47:55，平台 `/health` 返回 status=ok、engine.ok=true；前端 `/front/` 返回 HTTP 200。
- 原 Doris 实例和已有数据库沿用上轮部署；本轮仅重启本任务管理的本地应用、引擎、前端和 SSH 隧道。

本轮没有新增或运行测试，没有执行写入工单、自动任务、重试或故障注入；上述编译和启动结果不构成这些路径的功能回归结论。PostgreSQL 仍缺少当前平台上的真实数据源验收。上一轮真实连接、库表结构和 Doris 只读查询证据见 [Doris 接入报告](doris-deployment-2026-12-05.md)，不能视为本轮重复验证。

持续生效的接口说明见 [主程序引擎契约](../../src/lib/dbengine/design.md)。
