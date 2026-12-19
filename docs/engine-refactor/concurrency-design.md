# 查询与 SQL 变更的并发治理

状态：已实施持久执行队列与跨引擎实例共享预算。适用范围：主程序 `src/` 与引擎 `engine/`；平台元数据库继续使用 MySQL。未完成事项统一见[待验证清单](../PENDING_VALIDATION.md)。

## 准入与连接预算

主程序管理业务流程和变更准入，引擎独占目标数据源操作。引擎的 Source、Read、Check、Query、Exec、OSC 共用 `governance`，在预检和建连前原子取得类别、用户、数据源、资源组及进程名额；同一数据源或同一资源组的变更串行。数据源地址轮换时仍按 SourceID 限制同源变更。

资源组默认按规范化的 `host:port` 识别，数据库名、schema、账号和连接池不是物理库身份。DNS 别名、解析后的 IP、代理、故障转移节点、Redis Cluster 节点和 MongoDB/SRV 发现的成员须通过 `groups` 映射到同一组；请求地址和驱动实际 Dial 地址可能不同。程序不会自动证明不同端点属于同一物理库；遗漏映射会拆开该库的组额度。

SQL、MongoDB、Redis、HBase、复制流、gh-ost 和 OSC 源端回执连接都在真实 Dial 前预留 socket 名额，握手失败或连接关闭后归还。SQL 池压力时先回收没有借用者的缓存池，再决定是否拒绝新连接。主程序元数据库、OSC 控制日志（每副本最多 8 条）及资源控制日志（每副本最多 2 条）使用独立连接池；若与业务库共用实例，应加上控制连接、运维和其他客户端预留后核算实例容量。

主程序通过 MySQL 实例锁保持单主，持久队列要求启用该锁。引擎在本地准入后，使用独立 MySQL 控制日志统一分配所有副本的请求与 socket 额度，同源或同组变更在副本间串行。设置 `ENGINE_GOVERNANCE_DSN` 启用；未设置时复用 `ENGINE_OSC_DSN`。两个 DSN 都为空时只有单进程治理，多副本部署必须显式配置共同控制库，不能把本地额度当作共享预算。所有副本的预算和别名分组必须完全一致，配置摘要不符则拒绝启动或继续准入。

共享日志的 `held` 和 `unknown` 占用不按 TTL 回收。控制库分区或实例强退不能证明源端操作结束，其他实例继续计算这些占用并阻止同源写入。只有尚未获得派发权的过期 `waiting` 行可以清除。正常关闭先等待请求及 OSC 收尾，再关闭所有追踪的源连接；释放落库失败时，仅原 owner 对自己已确认结束或 Close 的占用重试释放。

## 配置

示例为 [`engine/resources.example.json`](../../engine/resources.example.json)。两个进程读取同一结构的 JSON 配置，未指定路径使用默认值；只覆盖部分字段时其余字段取默认值。未知字段、无效额度、类别之和超过全局额度、无效或冲突端点、等待超过 30 秒均拒绝启动。不支持在线替换治理器。共享控制库的配置摘要固定；调整预算或分组须安排维护窗口，停掉全部旧副本，核清占用并备份控制日志，再由管理员统一更新控制配置及所有副本，不能仅改一个副本的 JSON 后重启。

PowerShell，在仓库根目录、启动两个进程之前设置：

```powershell
$env:ENGINE_RESOURCE_CONFIG = 'C:\deploy\yearning\resources.json'
$env:YEARNING_RESOURCE_CONFIG = $env:ENGINE_RESOURCE_CONFIG
# 通过受保护的环境或密钥系统提供控制库 DSN；不要写入仓库。
# ENGINE_GOVERNANCE_DSN 未设置时复用 ENGINE_OSC_DSN。
```

| 字段 | 默认值 | 含义 |
| --- | --- | --- |
| `global` | 24 | 同时运行的引擎请求总数 |
| `reads` / `reviews` / `changes` | 16 / 4 / 4 | 读取、审核及元数据、变更分别限制 |
| `per_group` / `per_source` / `per_user` | 8 / 8 / 2 | 资源组、源、操作者的活动请求上限 |
| `queue` / `queue_per_user` | 64 / 4 | 等待请求总数及每用户上限；主程序持久队列和引擎共享队列分别应用 |
| `wait_millis` | 2000 | 等待准入的最长时间，也受请求截止时间约束 |
| `connections` / `group_connections` | 64 / 16 | 真实源端 socket 总数及每组上限 |
| `groups` | 空映射 | 将 `host:port` 别名映射到稳定组名 |

类别额度为各自上限，不支持借用其他类别的剩余额度。组内读取最多使用 `per_group - 2` 个名额，审核最多占到 `per_group - 1`，为变更留出空间。此处预留的是请求名额；socket 额度没有独立类别预留，耗尽时仍会明确拒绝新连接。默认值是部署起点，不能当作生产吞吐承诺。

主程序的 `YEARNING_RESOURCE_CONFIG` 用于统一变更入口；查询和元数据的跨入口限制在引擎执行。Actor 从服务端身份或任务身份传递，缺失时归入 `internal`，实际读取仍要求非空操作者。引擎 HTTP 只允许可信主程序调用，不能将 Actor 当作客户端可自行声明的授权凭据。

## 等待、取消与执行状态

引擎等待队列有界，调度最早可运行的请求；繁忙数据源不会阻塞其他用户在空闲源上的请求，同一用户内部保持顺序。不保证租户权重或严格轮转公平。Context 中的同组准入凭证使 Source 预览等嵌套操作只计一次。等待超时或队列已满返回“资源繁忙：并发或连接预算已满”，不会无限等待。

人工、最终审批立即执行、重试、批次、定时及自动任务均先提交持久执行意图；工单与排队审计同事务提交，自动任务意图参与提单事务。队列保留 actor、SQL/源/修订摘要、定时时间、等待原因、执行限额和 owner，客户端不能指定这些字段。队列已满时拒绝提交执行意图，不提前派发。

[队列调度器](../../src/scheduler/queue.go)每 500 毫秒扫描到期的 `Waiting` 工单，按 `queue_at, id` 排序，同轮按用户和数据源去重。先用条件更新（CAS）从 `queued` 认领为 `claimed`，工单仍为 `Waiting`。批次前序须确认完成，不能越过失败或未知的子工单。派发前由[业务回调](../../src/handler/order/audit/scheduler.go)复核权限、内容摘要、DBA 条件和自动任务状态，通过[资源准入](../../src/scheduler/admission.go)后才可转为 `running` / `Executing`。

`queue_state` 表示调度进度，不替代工单状态或执行证据。`queue_reason` 提供等待、阻止或收尾原因。

| 队列状态 | 含义与处理 |
| --- | --- |
| `queued` / `claimed` | 等待调度 / 已认领但未派发。取消未派发请求时，状态与审计一同提交。 |
| `running` | 已进入执行阶段。原生取消会通知执行上下文，不能据此认定写入已停止。 |
| `blocked` / `cancelled` | 执行条件不满足 / 请求已取消。先核对原因，再决定是否重新申请执行。 |
| `done` | 调度结束，可能成功也可能失败，查看工单结果和执行记录。 |
| `unknown` | 证据不足，禁止自动重放。先核对目标数据、审计及适用的 OSC 回执。 |

### 主实例启动与中断恢复

持锁实例在就绪前[核对中断任务](../../src/scheduler/recovery.go)，扫描 `claimed`、`running` 及兼容状态 `cancelling`。按以下优先级判断：

1. 任一命令或尝试有 `unknown` 证据，队列保持 `unknown`，即使工单已标记结束。
2. 仅 `Waiting + claimed` 且无执行记录，或该组合下所有记录及非空尝试状态均为 `not_started`，才回到 `queued`。
3. 无未知证据的已完成或已失败工单收尾为 `done`；其余中断状态转 `unknown`，不重派。

正常收尾时工单、队列及自动任务流程进度同事务更新，落库失败保留保护状态。未核清队列不归档。主实例切换时停止本地 OSC 轮询，不向远端重发 start，也不把退出当作用户取消；接管实例按持久回执对账。见[单主部署](../DEPLOY_K8S.md#51-可选单主多备自动接管)。

引擎在准入阶段拒绝 Exec 时，整单及记录明确为 `not_started`。进入派发后的网络异常、结果落库失败或未知结果仍遵守原有执行证据约定，不自动重放。OSC 的 start 成功后把名额移交实际后台 worker，迁移及收尾结束才释放；status/cancel 不申请 Change 名额。共享日志中的 unknown 目标占用继续保留，进程内准入不代替持久任务所有权。

WebSocket 每条命令重新校验令牌、审批和源权限。独立接收循环在断线时取消当前 Read，最多缓存一条待处理消息，消息上限 1 MiB、写入期限 5 秒。查询成功但审计落库失败时返回错误并停止返回结果；查询失败后的审计写入失败也明确返回。引擎 Read 的 60 秒总期限包含准入等待、预检和多条读取，主程序调用期限为 65 秒。

## 池所有权与结果边界

[`sqlpool`](../../engine/sqlpool/cache.go) 统一管理 SQL lease：最多 64 个缓存项，5 分钟无借用回收，每分钟维护；每池最多保留一个 idle socket。有效连接配置参与缓存键，轮换后使用新池，旧池在无借用时淘汰。lease Close 只归还引用，不关闭其他请求正在使用的池。带 USE、临时对象或事务会话状态的固定连接结束时丢弃，避免状态串到下一请求。

共享池 `MaxOpenConns=0`，真实连接仍由统一 Dial 预算限制。查询会话与监控会话可能同时借用同池，小的池内等待上限会形成循环等待，因此不能用随意调小单池上限替代总预算。Doris 专用执行会话、OSC 回执等独立池同样经过 socket 预算；MongoDB、Redis 客户端按请求关闭。

Read 默认最多 1000 行，超过 10000 的请求回落到 1000；最多 100 条语句、总结果 JSON 预算 20 MiB，超限不返回部分结果，源专属规则继续生效。引擎 HTTP 在解码前申请 `global + queue` 个槽位，整个响应写完后才释放，满时返回 429；OSC 请求另有 2 个有界控制槽，健康检查独立。生产 HTTP 读超时 30 秒、写超时 6 分钟，慢上传、慢响应和断线均不能无限累积处理器。

20 MiB 是编码结果预算，不能当作驱动解码、单个超大字段或整个进程的内存硬上限。部署须结合允许的同时响应数、最大字段、HTTP 上传上限、WebSocket 连接数及其他进程留出内存。`-race` 会增加内存消耗；隔离环境容量测试只说明已覆盖负载的行为，不承诺任意数据形态下的内存或吞吐。

## 指标与验证入口

引擎 metrics 提供以下指标，本地计数器随进程重启清零，共享 gauge 读取共同控制日志。主程序本地变更治理器没有独立导出的同名指标。

| 指标 | 用途 |
| --- | --- |
| `engine_admission_active` / `queued` | 活动与等待数 |
| `engine_admission_active_read` / `active_review` / `active_change` | 类别占用，OSC 后台期间持续计数 |
| `engine_admission_rejected_total` / `admitted_total` / `wait_seconds_sum` | 拒绝、准入及累计等待 |
| `engine_admission_wait_seconds{quantile="0.95"/"0.99"}` | 包含共享准入的近期等待 P95/P99 |
| `engine_execution_seconds{class=...,quantile=...}` | 读取、审核及变更的近期执行 P95/P99 |
| `engine_shared_resource_enabled` / `available` | 共享治理是否启用及控制库可用性 |
| `engine_shared_requests` / `sockets` / `waiting` / `unknown` | 控制日志中所有副本的占用；多个副本抓取时不能求和 |
| `engine_source_connections` / `connections_limit` / `connections_rejected_total` | 所有受管 socket 占用、上限和拒绝 |
| `engine_source_group_connections{group_id=...}` / `engine_source_group_connections_limit` | 组占用及组上限，组 ID 为组名 SHA-256 前 16 位 |
| `engine_source_pools` / `engine_source_pool_open` / `in_use` / `idle` | SQL 缓存及连接利用率 |
| `engine_source_pool_wait_count` / `wait_seconds` | 当前缓存池聚合等待统计，池淘汰后其累计值不再参与聚合 |

指标表中缩写沿用该行首个指标的公共前缀。分位数来自每实例最多 2048 个近期样本，不能跨实例相加；共享 gauge 从共同控制日志读取，也不能对副本求和。其余本地计数随进程重启清零。

测试入口：`engine/governance/shared_test.go` 与 `partition_live_test.go` 覆盖真实控制库、多 owner、正常/强制退出和 TCP 分区；`engine/internal/server/concurrency_live_test.go`、`overload_live_test.go` 覆盖物理连接、分阶段过载、真实慢客户端、大结果和锁等待取消；`src/handler/order/audit/scheduler_live_test.go`、`src/acceptance/queue_live_test.go` 覆盖持久意图、审计失败、竞争、权限、未知结果及部署入口。环境说明见[引擎 README](../../engine/README.md#构建与测试)。真实测试只能连接隔离测试实例，不调整目标规格来代替治理。主程序切换演练见[待验证清单](../PENDING_VALIDATION.md)。

## 未知占用的人工对账

构建 `engine/cmd/resourcectl`，使用与引擎相同的资源配置和受保护控制 DSN。默认只列出占用。先停止对应 owner，再核对源端会话、目标表、临时表和工单/控制审计；证据完整后指定精确 ID：

```sh
resourcectl -resolve <reservation-id> -owner-stopped -evidence "实例退出和源端会话、目标、临时表及审计核对的具体证据"
```

工具将证据写入 `engine_resource_events` 后，在同一事务中释放占用。它不会判定业务成功，也不会重放工单；释放资源后仍须分别处理业务 unknown。不能证明执行结束时继续保留占用，不能按时间戳或批量删行绕过对账。
