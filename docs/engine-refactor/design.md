# 多引擎实施设计

> 状态：历史设计 / 阶段记录。当前行为与后续证据见[专题索引](README.md)；本文中的待办、进程和部署状态保留当时语义。

2026-11-28。依据已批准的 REDIS_ENGINE_REFACTOR_PLAN.md，执行顺序为公共接入、MongoDB、Redis。只有 MySQL 保持历史兼容。

## 公共接入

共享描述目录给出 kind、DBType、语法、资源类型、操作能力和数量单位。引擎通过注册处理器调度 Check/Exec/Query，未知类型拒绝；历史空类型仅兼容 MySQL。主服务复用 dbengine，权限和审批流程保持统一。

## MongoDB

连接配置由共享 mongoconn 实现校验、认证、TLS 和调用者取消；审核、提交和执行复用共享命令语义。执行前使用最新规则复检；批量写错误、部分成功和网络不确定结果不得标为成功，不生成无法证明正确的自动恢复。快照限制文档和字节，规则配置改为引擎命名空间。

## Redis

MongoDB 完成验证后再统一 Redis 命令语义与连接，执行前规则复检，明确目标 DB、读写键、子命令和结果确定性。快照前检查预算，保留过期语义；查询结果有预算，未知写入结果不自动重放。

## 验证与边界

每项新行为先补失败测试再实现。真实数据库写入只在显式配置隔离环境后运行；本轮不沿用会话中的真实凭据。MySQL 做兼容回归，其他引擎按新契约验收。未实现的事务、并发恢复或执行前持久化不得写成已有保障。

## 本轮收敛后的契约

MongoDB/Redis 连接采用 kind 和互斥的引擎配置对象；地址不允许携带凭据，认证及 PEM 继续通过公共字段处理。两个引擎的非空规则对象采用统一命名空间，管理入口拒绝未知字段。主服务、引擎和前端须同版本发布，旧开发配置重新填写，MySQL 原字段和调用语义继续使用。

非 MySQL 工单派发前提交 unknown 保护记录，保存当时的规则版本和规则快照。只有全部结果明确 not_started 才能重新派发；transport 异常、结果落库失败、partial/unknown 均不能自动重放。保护记录复用为第一条结果，避免重复显示和重复汇总。

恢复只交付人工审核候选：绑定数据源指纹、工单、库和时间，不能直接当作 SQL 回放。Redis proxy 目前仅开放连接、元数据和只读查询，写操作在连接前拒绝；原生 Cluster 写入只允许所有涉及键同槽。MongoDB 快照与写入不构成事务，并发时不能承诺严格影响数上限或安全恢复。


## 2026-11-29 单一契约与公共引擎接入（本轮）

用户已确认设计，按「只有一个版本、不做旧版本兼容」和「所有数据源引擎都通过公共引擎接入」执行。

### 目标

1. 连接、规则、规则集、引擎能力目录全部去掉显式版本字段与版本校验；不保留双读、自动转换、旧格式兼容层。
2. `CheckRequest` / `ExecRequest` 只有一个规则字段 `RuleSet *AuditRole`。原 `Rule` / `Rules` 与 `RuleSet []byte`（Definition JSON）是同一请求上的两条并行通道，删除后者这一 v2 分叉；五种方言统一消费 `*AuditRole`。
3. 保留 `ruleset` 包、`CoreRules.Definition` 持久化与 `MongoDefinitionFromAPI` / `MongoDefinitionToAPI`：它们是「按数据源绑定规则集 + DBA 硬底线」的实现载体，用户明确要求保留功能。引擎侧由 `RuleSet` 现场构造 Definition 后仍执行 `EnforceMongoDBAApprovalRules` 与 `ValidateMongoDefinition`，能力不因删除线通道而丢失。
4. `ManifestRule.LegacyID` 去掉 legacy 语义，改名 `AuditRoleField`（`json:"audit_role_field"`）；`Manifest.SchemaVersion` 删除。规则清单列继续展示 ID 与 AuditRole 字段的映射。
5. 五个引擎（mysql / postgres / mongodb / redis / doris）的能力描述统一由 `engine/api.EngineByKind` / `EngineByDBType` 提供，服务端 `engine/internal/server/registry.go` 与主程序 `src/lib/dbengine/registry.go` 分别按 kind / db_type 分派；删除 MySQL 的空 kind 兜底、扁平规则特例、旧 `ip`/`port` 回退和执行结果的 MySQL 专用分支，前端所有引擎按 `/fetch/engines` 目录渲染。

### 不删除

- `/api/v2` 是应用接口路径前缀，不是数据源版本。
- 应用版本字符串、AGPL 许可文案、GORM `SkipInitializeWithVersion`、MySQL `explain_json_format_version`、bytebase 生成代码。
- `CoreSqlRecord.RuleVersion` 工单执行记录字段（记录当时规则快照，非数据源版本）。

### 验收

- `cd engine && go test ./...`、仓库根 `go test ./...`、`pnpm test`、`vue-tsc --noEmit`、`vite build`、`go build` 全绿。
- 全仓搜索无 `ConnectionVersion` / `RulesVersion` / `SchemaVersion` / `export_version` / `history_version` / `version: 1`（数据源契约语义）。
- 浏览器复核：MongoDB / Redis 规则名下的稳定键标签、工单项目行「展开/收起」按钮、五种数据源新增/编辑表单。
