# 主程序与数据源引擎契约

[实施与扩展指南](../../../docs/engine-refactor/engine-ownership-implementation.md) · [引擎接口](../../../engine/README.md#接口)

## 职责

主程序管理身份、权限、审批、工单、规则加载、调度、执行证据、结果持久化和通知。主程序从元数据库重新加载数据源，解密口令，构造服务端请求；不能使用浏览器传来的连接参数替换持久化配置。

引擎管理业务数据源连接、TLS、会话、元数据、补全、查询预检、实际取数、变更执行及恢复产物。SQL 连接池由引擎按[资源预算](../../../docs/engine-refactor/concurrency-design.md)缓存和复用；请求结束不代表物理连接已关闭。主程序的 `lib/dbengine` 是业务策略与远程访问门面；各适配器通过 `remoteSource` 共用元数据、连接探活、对象检查与补全转发。注册表保留组合接口 `Engine`，调用方按职责使用 `MetadataReader`、`Identity`、`ChangeValidator` 等能力。对象页签、在线变更和执行计划展示字段以 `engine/api.EngineDescriptor` 为准，更新字段后执行 `go generate ./tools/contracts`。

## 调用路径

```mermaid
flowchart LR
    UI[页面 / API] --> Host[主程序：权限、审批、调度]
    Host --> RPC[engine/api + HTTP]
    RPC --> Engine[引擎：校验、连接、数据操作]
    Engine --> Sources[MySQL / PostgreSQL / MongoDB / Redis / Doris / HBase]
    Host --> Meta[平台 MySQL：工单、规则、审计]
```

| 用途 | 契约 | 说明 |
| --- | --- | --- |
| 能力目录 | `GET /engines` | 主程序的 `GET /api/fetch/engines` 经 JWT 鉴权后返回同版 `api.Engines()`，不是对远端引擎的健康检查 |
| 查询预检 | `POST /query` | 检查与准备查询，不返回业务行 |
| 合并 ALTER | `POST /merge-alter-tables` | 合并语句，不执行变更 |
| 探活、元数据、补全、对象信息 | `SourceRequest` / `SourceReply`，`/source` | 各数据源按能力共用操作枚举与 DTO |
| 实际只读查询 | `ReadRequest` / `ReadReply`，`/read` | 引擎先审核，再执行受预算限制的读取 |
| 提交及执行前审核 | `CheckRequest` / `CheckReply`，`/check` | 沿用公共审核接口与规则结果 |
| 原生变更 | `ExecRequest` / `ExecReply`，`/exec` | 保留既有执行证据、事务与恢复语义 |
| MySQL 在线 DDL | `OSCRequest` / `OSCReply`，`/osc` | 主程序保存证据并轮询；引擎运行 gh-ost |

主程序的 HTTP、WebSocket 业务接口统一使用 `/api` 前缀，引擎接口直接挂在根路径。两者均不提供版本路径别名。除能力目录使用 GET 外，表中引擎操作均为 POST。Source、Read、OSC 请求必须携带 `version=1`（`DataSourceContractVersion`）。没有本地连接回退，传输失败不自动重放。

## 查询与授权

六种可写源的单笔和批量变更通过同一个工单准备入口，在落库前调用 `audit.CheckChange`；SQL 助手提单与真实 SQL 修订复用该审核。各适配器通过 `classifyChange` 解析命令；单笔、项目申请先通过 `ClassifyChange` 识别类型并校验对应权限。提交和修订时 `BindChange` 重新解析，对比已授权类型并覆盖客户端的展示摘要（引擎、分类、操作），再由公共 `CheckRequest` 调用对应引擎审核生效规则，并检查自定义文本规则。审核失败或结果不完整时拒绝提交；批量任一明细失败则整批不落库。非测试源命中 error 时阻止提交。新工单不支持示例提单，历史工单中待 DBA 补充的示例 SQL 不可执行，真实 SQL 修订必须完成同一审核。连接及原生校验始终在引擎中完成。

WebSocket 每条查询重新检查 token、当前查询审批和数据源权限，然后重新加载数据源与规则。客户端的 schema 和命令作为待校验输入传给引擎。引擎拒绝缺失规则、缺失操作者、错误契约版本及不支持的数据源。

引擎保留 SQL 只读事务、原生只读命令白名单、PostgreSQL 查询监控与预算、MongoDB 游标和响应预算、Redis 分页及部署预算。脱敏在引擎产生结果时完成。SQL 返回列无法证明来源时按整行脱敏，MongoDB 隐藏动态键和值，Redis 继续按既有命令结果形态处理。主程序负责审计与指标，不接触原生查询连接。

六类数据源都只存 `data_source` 作用域的 `Definition`。保存绑定和运行时共用 `ResolveDefinition`：`rule_id=0` 按 `Kind()` 逐次读取 `default_key`，正整数只认同方言自定义规则。两者不合并；缺失、编译失败或默认规则启用清单中 `effect=permission` 的项均阻断。平台行数上限和连接用途限制独立生效。

[HBase](../../../docs/engine-refactor/hbase-datasource-design.md) 按源隔离查询、单元格 DML、增量 DDL 与管理操作，变更要求显式绑定自定义规则和审批证据，只读源可用类型默认规则。不提供助手入口。

Redis 对象预览由引擎生成受限命令，通过同一个 Read 审核取数流程执行；主程序保存返回的审计命令。AI MongoDB 目录读取 validator 与索引，不抽样业务文档；查询树的结构抽样能力仍由引擎执行。

## 结果与执行证据

`QueryResult`、字段、索引、对象请求与详情统一定义在 `engine/api`。主程序使用别名保持页面结果结构。结果中的源错误不得作为可以重新派发写入的依据。

`not_started` 才表示确认没有开始。已派发、响应丢失、引擎重启或迁移失败而无法确认时保留 `unknown`，主程序禁止自动重放。平台元数据库更新失败仍按结果无法确认处理，不降级为成功。

六种可写源适配器统一声明 `RetryByEvidence`：派发前提交持久保护记录，结果和成功审计事务落库。全部命令和尝试均为 `not_started` 才可重试完整命令。MySQL 不能按 SQL 文本推算剩余语句；历史记录缺少执行证据时需要人工核对并另行提单。

## 实现边界

原生连接、SQL 会话、对象查询和 gh-ost 的实现与测试位于引擎模块。`TestHostDoesNotImportBusinessDatasourceClients` 检查主程序生产代码的依赖边界，禁止重新引入原生业务数据源客户端。共享策略只做输入和风险分类；实际连接、查询及变更统一由引擎执行。

## 扩展约束

新数据源先扩展公共类型与能力目录，再在引擎实现并注册元数据、读取、审核、执行及所支持的恢复能力。主程序只补充业务策略、配置持久化、权限和必要界面。提单自动经过公共审核入口，适配器须实现命令与工单类型校验，引擎须返回完整审核结果；不能用本地格式校验替代规则审核。能力不支持时显式拒绝，禁止复用 MySQL 作为默认执行通道。新类型需要同时维护元数据适配器注册与审核执行注册，当前不是动态插件加载机制。
