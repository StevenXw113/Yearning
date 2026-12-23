# 引擎架构与专题指南

更新日期：2026-12-19。[返回文档导航](../README.md)。本目录维护现行职责、接口和设计；未验证问题及待实施状态统一见[待验证清单](../PENDING_VALIDATION.md)。

## 调用关系

```mermaid
flowchart LR
    UI[浏览器] -->|业务 API| App[Yearning 主实例]
    App -->|权限、工单、审计| Meta[(平台 MySQL)]
    App --> Queue[进程内调度器]
    Queue -->|认领、恢复、执行证据| Meta
    App -->|元数据、查询、审核| Engine[独立引擎]
    Queue -->|通过业务回调派发变更| Engine
    Engine --> Sources[(业务数据源)]
    Engine -->|共享预算或 OSC| Store[(可选控制库)]
    Backup[可选备实例] -. 竞争同一会话锁 .-> Meta
```

调度器在主程序进程中运行，队列记录持久化在平台库。引擎不审批工单；主程序不直接访问业务库。用户查询经主程序鉴权后走读取接口，引擎在取数前做预检，不进入变更队列。引擎副本的共享预算与主程序选主是两套独立机制，前者不提供主程序互斥，后者也不限制多个引擎的总连接数。

## 专题入口

| 文档 | 内容 |
| --- | --- |
| [职责划分与新数据源接入](engine-ownership-implementation.md) | 主程序编排流程，引擎独占业务数据源操作，各数据源共用契约 |
| [公共契约](../../src/lib/dbengine/design.md) | Source、Read、Check、Exec、OSC 的职责和错误语义 |
| [DBA 特批](dba-approval.md) | 高危操作的审批及执行门禁 |
| [DDL 与执行进度](ddl-execution-and-progress.md) | 原生变更、远程 gh-ost、进度及防重放 |
| [SQL 示例修订](sql-example-revision.md) | DBA 修订及重新审批规则 |
| [对象工作区](object-workspace.md) | 对象浏览与受限预览 |
| [规则和 PostgreSQL 参数](rule-completion-and-postgres-parameters.md) | 规则目录及资源预算参数 |

[并发治理](concurrency-design.md)说明持久队列、跨引擎共享预算、取消及未知占用对账。[HBase 接入](hbase-datasource-design.md)默认关闭，生产模式要求 mTLS、Kerberos 和分布式集群。Get 和有界 Scan 使用全局或数据源专用的 HBase 查询规则。单元格变更、增量 DDL 和管理工单要求独立网关、专用规则集和 DBA 特批。

## 主程序职责与运行约束

主程序负责编排，引擎负责访问业务数据源；队列沿用元数据库事务，不引入额外消息服务。

- **能力接口与契约。** [主程序](../../src/lib/dbengine/engine.go)和[引擎](../../engine/internal/datasource/engine.go)按连接、规则、元数据、对象、查询树和变更等职责组合 `Engine`。只读助手依赖 `MetadataReader`，不需要执行能力。各数据源的对象页签、在线变更和执行计划能力来自[公共目录](../../engine/api/engines.go)，权限和审批仍由服务端判定。更新类型和工单状态后按[开发指南](../DEVELOPMENT.md)生成前端契约。
- **持久队列。** [审核层](../../src/handler/order/audit/scheduler.go)负责业务预检、权限及执行回调；[队列](../../src/scheduler/queue.go)持有认领、取消、容量和收尾状态，[资源准入](../../src/scheduler/admission.go)独立管理并发名额。入队意图和流水同事务提交，派发前再次验证指纹和审批；远程 OSC 任务保留名额至本地轮询结束。
- **单主生命周期。** [主程序](../../src/service/yearning.go)先监听探针，再竞争[命名锁](../../src/service/instancelock.go)。只有持锁实例执行升级、加载设置和[队列恢复](../../src/scheduler/recovery.go)。[主实例生命周期](../../src/service/primary.go)统一管理 HTTP、队列、[定时任务](../../src/service/cron.go)、OSC 对账和清理。默认单实例，可选择单主多备；并非多主调度。部署限制与切换步骤见 [Kubernetes 指南](../DEPLOY_K8S.md#51-可选单主多备自动接管)，实机验证缺口见[统一清单](../PENDING_VALIDATION.md)。

## 主实例的后台任务

只有主实例运行以下任务。定时任务按主程序所在时区触发，同一项上轮未结束时跳过当前轮次。停机先撤销就绪，再取消任务并等待收尾；不要在每个副本上另配同一套外部定时作业。

| 时机 | 行为 |
| --- | --- |
| 每分钟 | 检查到期的延迟工单并入队，不直接执行；检查超时工单和到期查询授权。超时自愈排除 gh-ost。 |
| 每日 02:15、03:30 | 分别统计前一天工单和按配置执行归档。数据库时区应与统计口径一致。 |
| 启动及每轮结束 10 秒后 | 对账远端 OSC，单轮限时 45 秒；只读取已有任务的状态和证据。 |
| 随主实例生命周期 | [执行队列](concurrency-design.md)、助手会话保留清理和登录尝试清理。 |

排查时先看[探针和指标](../OBSERVABILITY.md)，再用工单号核对 `queue_state`、`queue_reason`、执行记录和审计流水。
