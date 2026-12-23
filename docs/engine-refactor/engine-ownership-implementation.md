# 主程序与引擎职责及数据源接入

[专题索引](README.md) · [公共能力目录](../../engine/api/engines.go)

## 职责划分

主程序统一处理身份、审批、权限、规则选择、工单调度、执行证据、审计持久化和通知。引擎负责目标数据源的连接与 TLS、元数据、补全、查询审核与实际读取、原生变更、恢复产物和 gh-ost 在线 DDL。

MongoDB 的拓扑事实、当前与预计最终集合快照、真实 queryPlanner 及写入前复检也由引擎负责，通过现有 `Record.Findings` / `Record.Plan` 返回。主程序持久化证据与规则快照，并在审核和执行结果页展示；UNKNOWN 按规则级别处理，不能被解释成通过。支持范围见 [MongoDB 规则模块](../../engine/internal/mongocheck/README.md#运行时事实finalmetadata-与真实计划)。

| 层 | 代码入口 | 职责 |
| --- | --- | --- |
| 公共契约 | `engine/api`、`tools/contracts` | 能力目录、版本、请求与结果 DTO；生成前端描述符和工单状态 |
| 主程序生命周期 | `src/service` | 单主互斥、就绪、升级、定时任务和排空 |
| 调度与业务复检 | `src/scheduler`、`src/handler/order/audit/scheduler.go` | 队列认领、资源准入、恢复；审核层处理权限、指纹和回调 |
| 主程序传输 | `src/lib/calls/client.go`、`convert.go` | 持久化数据源转换、口令解密、HTTP、错误与指标 |
| 主程序元数据门面 | `src/lib/dbengine/remote.go` | 各适配器统一派发；不持有目标连接 |
| 主程序查询入口 | `src/handler/personal/query.go`、`engine_read.go` | 每条命令复核审批与权限、请求引擎、落审计 |
| 引擎入口 | `engine/internal/server/source.go`、`read.go`、`osc.go` | RPC 校验、规则审核、超时和结果预算 |
| 引擎适配器 | `engine/internal/datasource` | 各数据源元数据、读取及结果转换 |
| 引擎连接 | `engine/internal/sourceconn` | 原生连接、TLS、会话与资源释放 |
| 在线 DDL | `engine/internal/osc` | gh-ost 任务、取消、数值进度和完成状态 |

业务源类型编号为 `0=mysql`、`1=postgres`、`2=mongodb`、`3=redis`、`4=doris`、`5=hbase`。主程序和引擎均按职责组合 `Engine`，调用方只依赖所需能力；原生 SQL 会话只在引擎使用。

## 公共操作

Source、Read、OSC 共用 `version=1`、`Source` 身份及连接结构，未知版本直接拒绝。

| 接口 | 操作 / 输入 | 结果 |
| --- | --- | --- |
| `POST /v1/source` | `validate`、`test` | 配置校验、连接探活 |
| 同上 | `databases`、`collections`、`tree_databases`、`tree_collections` | 对象名称及树节点 |
| 同上 | `fields`、`catalog_fields`、`indexes`、`advisor`、`highlight` | 结构与补全；MongoDB AI 目录只读取 validator |
| 同上 | `inspect`、`key_detail`、`preview` | 对象信息、Redis 元信息和受限预览 |
| `POST /v1/read` | actor、source、rules、schema、SQL/命令、limit | 审核后的查询结果、审计说明、分页标志 |
| `POST /v1/osc` | `validate`、`start`、`status`、`cancel` | 任务标识、状态、数值进度 |

`/v1/check` 负责提交审核，`/v1/exec` 负责原生变更；`/v1/query` 仅供预检，各源实际查询走 `/v1/read`。Source、Read、OSC 客户端单次派发，业务层可再查 status，不能因网络异常重新 start 或 Exec。

## 权限、预算与资源

查询入口使用服务端加载的数据源；WebSocket 建立后的每条命令重新复核 token、审批、数据源绑定和权限。规则不可用时阻断读取。元数据入口继续使用原有资源授权，平台数据库错误不得触发目标数据源连接。

Source 超时 30 秒；Read 总超时 60 秒，主程序调用期限 65 秒。默认行数 1000，超过 10000 的请求回落到 1000；PostgreSQL、MongoDB、Redis 和 HBase 继续应用各自更严格的规则或部署预算。单次 Read 最多 100 条语句，总结果 JSON 预算 20 MiB；Redis 对象预览最多 256 KiB。JSON 编码、原生响应和进程内存并不是同一个预算指标，这些限制不代表跨请求的总连接或内存准入。

如需覆盖 Redis 查询预算，在**引擎进程或引擎容器**配置以下环境变量：

- `YEARNING_REDIS_QUERY_MAX_ROWS`，默认 1000。
- `YEARNING_REDIS_QUERY_MAX_BYTES`，默认 4 MiB。
- `YEARNING_REDIS_QUERY_TIMEOUT_MS`，默认 30000，允许 1～30000。

读取和元数据操作结束后归还 SQL lease，关闭请求游标和专用客户端，取消与超时沿 RPC 传入原生操作。读取、元数据、审核及执行使用统一 SQL 缓存：最多 64 项、每池最多一个 idle socket、无借用 5 分钟回收；关闭 lease 不关闭其他请求使用的池。带会话状态的固定连接结束时丢弃。共享池的 MaxOpenConns 为 0，实际物理连接由统一 Dial 预算限制，避免查询和监控借用同池时循环等待。

引擎 Source、Read、Check、Query、Exec 和 OSC 接入用户、源、资源组及类别准入；socket 预算覆盖 SQL、MongoDB、Redis、HBase、复制流和 gh-ost。主程序人工、立即审批、定时、自动和批量变更先提交持久执行队列与审计，调度器先认领，再复核权限、内容与准入条件，最后原子转入执行，未知写入不重放。引擎通过共同 MySQL 控制日志在副本间共享预算并保持同源变更排他，分区或强退后的未确认占用继续保留；OSC 后台退出后才释放已确认名额。配置、默认值、别名映射、指标及人工对账见[并发治理指南](concurrency-design.md)。主程序不持有业务数据源连接池。


## 原生变更的持久执行保护

主程序在派发六种可写源的原生变更前锁定工单行并提交 `unknown` 执行记录。记录同时保存本次尝试状态；主程序未能提交保护记录时不调用引擎。结果、恢复候选和成功流程流水在同一事务保存，任何一步失败都保留原来的未知记录。工单失败状态表示流程中止，实际是否生效须结合 `ExecutionState`、`AttemptState` 和目标数据核对。

仅当所有命令记录与尝试状态均明确为 `not_started` 时，才可重新派发完整命令。MySQL 也不能按 SQL 文本定位续跑；旧记录、缺失证据、`partial`、`unknown` 和已确认执行的结果均不得自动重放。需要继续处理的变更应由 DBA 核对现场后重新提单审批。普通原生变更没有 OSC 的共享目标占用、租约和源端持久回执；不能把其 unknown 保护理解为可自动接管执行。

主程序强制退出并叠加元数据库不可用时，已提交的保护记录仍保留 `unknown`。元数据库恢复及进程重启不构成成功证明，普通原生执行不自动重放、重试或跳过。MongoDB、Redis、Doris 的目标写入可能在引擎退出后完成，仍需人工核对现场；工单流程状态不能单独推导提交结果。

可重复的故障测试入口及隔离要求见[开发指南](../DEVELOPMENT.md#故障重验)和[原生命令进程故障验证](../../docker/execution-validation/README.md)。

## 在线 DDL 的运行条件

默认使用 `native`，不按行数切换。MySQL 普通工单或批量子工单可在「DDL 方式」选择 `gh-ost`，审批人在详情核对 `ddl_method`。引擎[内嵌 gh-ost](../../engine/internal/third_party/gh-ost/README.yearning.md)，仅接受单条、单表 `ALTER TABLE`，列和索引定义不允许字面量、表达式或注释。提交时校验语句，运行时检查权限和 binlog。端口映射导致连接端口与 `@@port` 不同时，确认实例后可将 `[General].GhOstArgs` 设为 `--skip-port-validation`。

工单详情「执行进度」通过 WebSocket `/api/v2/audit/order/progress?work_id=...` 读取，每次复核查看权限。原生执行不估算百分比，gh-ost 的 `Copy` 只表示复制进度。完成以工单状态为准，错误见「结果」。升级前暂停新变更并等待在途迁移结束；主程序排空仅停止本地轮询。

主程序在 start 前保存未知执行证据，使用 `work_id` 作为任务标识。引擎执行前重新校验安全 ALTER 白名单、连接配置、规则和 DBA 特批。引擎运行 gh-ost；主程序轮询并持久化数值进度，只有明确完成且结果和流程记录落库成功才标记成功。派发或轮询失败、迁移失败、中止、引擎重启均不能作为重新执行依据。

引擎使用共享 MySQL 控制库中的 `osc_tasks`、`osc_task_events` 和 `osc_settings`，平台元数据库继续使用 MySQL。所有引擎副本须配置相同 `ENGINE_OSC_DSN` 和 `ENGINE_OSC_KEY`；控制库应使用独立数据库及专用账号。DSN 必须指定数据库，禁止 multiStatements；密钥为 32 字节随机值的 64 位十六进制表示。配置任一项时必须同时配置另一项，初始化失败拒绝启动。两项均未配置时只可校验 OSC，不接受 start。

任务 ID 永久防重，未确认任务的目标表占用不自动过期；每实例最多 32 个本地活动迁移。目标标识包含服务端 UUID、数据库及表名，并按服务端大小写规则归一化，数据源别名不能绕过同表占用。只有已确认成功才释放共享目标占用。任务请求以 AES-256-GCM 加密保存，包含源连接和原执行人；日志及响应不返回连接凭据。不同密钥连接已有控制库会被拒绝。备份恢复必须同时保留控制库、密钥和平台元数据库，不能回退任务日志后重新派发。

所有权包含实例随机标识、递增 epoch 和 30 秒租约；每 3 秒续约，时间使用控制库 UTC。创建、接管、取消意图、结果状态及对应事件在同一事务提交。续约、结果更新必须匹配 owner/epoch 及尚未过期的租约。控制库不可用、所有权变化或目标持锁连接丢失时请求停止本地迁移。源端另持有基于目标标识的 GET_LOCK。命名锁和租约都不能单独证明旧执行已经停止，因此接管者只负责对账，绝不启动第二个复制任务。

```mermaid
flowchart LR
    A[主程序先提交 unknown 证据] --> B[共享日志创建任务并占用目标]
    B --> C[引擎执行 gh-ost]
    C --> D[原子切表及回执改名]
    D --> E[核对目标、旧表及临时表]
    E --> F[持久化成功及任务事件]
    F --> G[平台事务提交执行证据、工单及审计]
    C --> H[退出或证据不足：unknown]
    H --> E
```

源端持久回执要求 MySQL 8.x 和 InnoDB。每个任务使用 `_yosc_<任务ID哈希前32位>_*` 命名空间，包含 `_gho`、`_del`、`_ghc` 和回执 `_pending` / `_committed`。切表前保存原表与待切入表的结构哈希，忽略表名和动态 AUTO_INCREMENT 计数；在 gh-ost 的同一条原子 RENAME TABLE 中将 pending 改名为 committed。切表 OK 包丢失时，后台依据已提交回执停止 gh-ost 重试，再进行结果对账。

成功必须同时满足：回执的任务及请求指纹匹配、pending 不存在、committed 存在、gho 不存在、del 存在，且目标结构匹配预期、del 结构匹配变更前结构。旧表和可能残留的 ghc 明确记录在 evidence.artifacts 中，不以清理成功推定切表成功。缺少回执、结构不符、目标实例 UUID 改变、凭据失效或连接失败均保留 unknown。旧表、回执和残留临时表由 DBA 在核对平台审计后清理，程序不自动删除证据或未知任务。

start/status/cancel 可到任一共享日志的引擎实例。查询直接读取共享状态；取消先提交持久意图，原所有者轮询后取消上下文，不向请求提供的任意 URL 转发凭据。`cancel_requested=true` 只代表请求已保存；切表已提交且证据完整时仍可确认成功，其余不确定结果保留 unknown。重复 start 一律拒绝，客户端不会重放。

引擎启动立即扫描过期任务，此后每 5 秒扫描；通过 CAS 争取 epoch 后只核对目标。未解决的 unknown 至少间隔 60 秒再对账，故障时保留目标占用。引擎正常退出时停止接收新任务、请求取消并在关闭期限内等待；强制退出或网络分区不会触发自动续跑。主程序启动后及每轮对账仅查询 status，按 ID 游标扫描，避免旧未知任务阻塞后续任务；通用超时自愈排除所有 gh-ost 工单。

恢复结果绑定工单 ID、数据源 ID、数据库、原始 SQL 和 SQLRevision 的摘要，缺少绑定、owner/epoch 或有效结构哈希时拒绝确认。平台确认在工单行锁保护下，将 `core_sql_records` 的状态及 `osc_receipt`、工单完成状态和执行流水放进同一事务。并发确认须保持幂等；事务失败保持原 unknown 证据，下一轮继续对账。平台不连接目标数据源。引擎恢复成功不能替代平台审计落库，只有平台事务提交后页面才显示完成。主程序定时任务只由持锁主实例执行，备用实例接管流程见[部署指南](../DEPLOY_K8S.md)。

可重复验证入口：引擎 `internal/osc/persistence_live_test.go`、`faults_live_test.go`，主程序 `osc_confirmation_live_test.go` 和 `src/acceptance/engine_live_test.go`。隔离环境与覆盖边界见[故障重验](../DEVELOPMENT.md#故障重验)。

## 新数据源接入步骤

1. 在 `engine/api/engines.go` 分配新 DBType 与 kind，声明 query/check/execute/indexes/recovery、`object_tabs`、`explain`、`online_schema_change` 等真实能力；不复用现有编号。必要时扩展 `ConnectionConfig` 的专属命名空间及校验，定义版本兼容策略，避免把新源字段塞进其他源的配置。
2. 在引擎连接层实现原生连接、严格 TLS、超时、取消、资源释放及脱敏错误。引擎不依赖平台 MySQL 或平台密钥，接收主程序构造的明文传输凭据。
3. 在 `engine/internal/datasource` 实现 Engine 契约并注册：连接校验与探活、元数据、对象检查、补全、Read。元数据仅返回约定 DTO；原生命令的解析、分页、结果预算和脱敏在引擎完成。不支持的操作返回明确错误。
4. 在引擎审核执行注册表 `engine/internal/server/registry.go` 注册 check/exec，需要时注册专用 query 预检；增加规则命名空间和规则目录。确认只读白名单、写入前规则、高危识别、执行证据和恢复策略。元数据适配器与审核执行注册必须同时完成；只有目录声明不代表接入成功。
5. 主程序注册该源的业务策略及远程门面，补充配置保存、规则选择、工单类型、权限绑定、重试策略和必要的界面/编辑器语言。复用统一审批、调度、审计、Read 和 Source 通道。主程序不添加原生客户端或目标连接。
6. 从仓库根目录执行 `go generate ./tools/contracts` 与 `go test ./tools/contracts ./src/archguard`，核对前端生成文件和能力展示。补充用户说明与运维配置。上线验收应覆盖权限撤销、只读绕过、规则失败、预算、脱敏、取消、结果未知及恢复限制，再进行真实源验证。每个新增源均需自身的协议、故障和恢复验收，进展统一记录在待验证清单中。

增加数据源不等于主程序零改动：新的连接表单、规则配置及业务能力可能需要主程序和前端配合；稳定的业务流程和引擎传输契约应复用。[HBase 接入](hbase-datasource-design.md)由引擎接入 Thrift2 或受控 Java 网关，不走 SQL 通道。主程序不持有 HBase 凭据或管理客户端。

## 升级与验证入口

停止新派发并核对在途操作，备份平台库、控制库和密钥，再成套发布主程序、引擎和前端。不假定混合版本兼容，不支持本地连接回退。跨主机部署配置令牌和 TLS/mTLS，确认引擎可访问目标源。

可重复验收入口是 `src/acceptance/engine_live_test.go`：`YEARNING_ACCEPTANCE_CONFIG` 指向隔离环境的受保护配置，`YEARNING_ACCEPTANCE_URL` 指向主程序，`YEARNING_ACCEPTANCE_TARGETS` 为显式指定的测试数据源和数据库，`YEARNING_ACCEPTANCE_EVIDENCE` 指向脱敏结果文件。测试创建临时申请人，管理员通过现有流程审批；结束后删除临时身份和目标对象，保留测试审批、执行及查询审计记录。

主程序架构测试禁止生产代码导入原生 PostgreSQL、MongoDB、Redis、Thrift 客户端和 gh-ost，原生 MySQL 驱动仅允许用于平台元数据连接。原生数据源测试在引擎模块单独运行。
