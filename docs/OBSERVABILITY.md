# 日志、指标与告警

[文档导航](README.md) · [主实例后台任务](engine-refactor/README.md#主实例的后台任务)

## 安全日志

HTTP 日志记录固定路由模板、白名单方法、状态码和耗时，不记录完整 URL、查询串、请求体、JWT、Cookie 或数据库原始错误。未知路径统一为 `unknown`。框架原始错误日志通道关闭，未处理的 HTTP 500 返回固定文本；业务 HTTP 200 响应仍按原有接口约定返回。

GORM 日志只记录固定事件和耗时，SQL formatter 不被调用，包括 `.Debug()` 场景。这样既不输出绑定参数，也不输出原始 SQL 中的字面量。原始业务 SQL、执行结果和回滚 SQL 仍属于受权限控制的工单/审计数据，并非被删除。

查询执行记录 `query_execution_completed`；工单记录 `order_execution_started` / `order_execution_completed`，gh-ost 异步迁移记录 `osc_execution_started` / `osc_execution_completed`，包含工单号、结果及耗时。审计写入失败记录固定事件和工单号，原始 SQL、驱动错误、连接串不进入这些日志。日志输出需由部署平台采集、限制访问及设置保留期。

## 主程序探针与切换

| 路径 | 用途 | 解释 |
| --- | --- | --- |
| `/livez` | 进程存活 | HTTP 监听后主、备均可返回 200；不检查业务就绪或引擎可用性。 |
| `/readyz` | 业务路由 | 仅完成初始化和队列恢复的持锁主实例返回 200。启动、备用和排空阶段返回 503。 |
| `/health` | 主程序与引擎状态摘要 | 主实例就绪后查看 `engine.ok`；HTTP 200 不代表真实业务源可用。 |
| `/metrics` | 主程序指标 | 只抓取就绪主实例。备用返回 503 属预期行为，不要按抓取失败告警。 |

按实例采集存活和就绪状态，核对同一部署只有一个就绪主实例。建议对持续无主、同时多主及主实例失锁异常退出单独告警；失锁后检查持锁会话、写节点路由与进程重启记录。切换期间可短暂没有就绪端点，不要用 `/livez` 代替 `/readyz` 分发流量。详见[部署约束](DEPLOY_K8S.md#51-可选单主多备自动接管)。

## 指标覆盖

| 路径 | 指标 | 边界 |
| --- | --- | --- |
| HTTP 请求 | `yearning_http_requests_total{route,method,result}`、`yearning_http_request_duration_seconds` | 固定模板和有限标签；HTTP 200 业务拒绝不能按状态区分 |
| HTTP 401/403 | `yearning_http_auth_denied_total` | 不代表每种业务越权拒绝或 WS 消息 |
| MySQL/PostgreSQL/MongoDB/Redis/Doris/HBase 查询执行 | `yearning_query_executions_total{engine,result}`、`yearning_query_execution_duration_seconds` | 记录进入执行器的尝试；审核前拒绝由引擎指标补充 |
| 工单执行 | `yearning_orders_total{type,result}`、`yearning_order_exec_duration_seconds` | 含同步失败出口与 gh-ost 异步迁移完成；工单详情「执行进度」显示真实状态及 gh-ost 复制进度 |
| 引擎通道 | `yearning_engine_rpc_total{method,result}`、`yearning_engine_rpc_duration_seconds`、`yearning_engine_unavailable_total` | 主应用视角的传输成败 |
| 引擎业务接口 | `engine_rpc_total{method,result}`、`engine_rpc_duration_seconds`、`engine_active_execs` | 含 400/401 和业务失败；历史 rpc 指标名保留兼容，实际为 HTTP |
| 审计写入 | `yearning_query_audit_failures_total`、`yearning_audit_persistence_failures_total` | 查询和工单结果持久化失败分别计数 |

上表的请求时长汇总只提供 count/sum/max（部分有 last），不能从这些值计算 p95/p99。平均耗时可用 `rate(..._sum[5m]) / clamp_min(rate(..._count[5m]), 0.001)`。引擎资源治理单独提供等待和执行分位数；WS 的 HTTP 时长不进入普通 HTTP 耗时统计。

count/sum 属于 summary，max/last 各自声明为独立 gauge，并提供 HELP/TYPE 元数据。

## 接入方式

主应用在 `/metrics` 导出指标。引擎需要显式增加 `-metrics-addr 127.0.0.1:13309`，在独立监听口导出 `/metrics`；实际端口按部署配置选择并检查占用。

[Prometheus 示例](../monitoring/prometheus.yml)默认抓取本机 8000 和 13309。容器或 Kubernetes 中替换为实际服务 DNS、端口及访问策略。主程序通过就绪端点发现，引擎按实例抓取。引擎业务端口的 `/healthz` 与独立指标端口不同。仅向可信运维网络开放探针和指标。

[告警规则](../monitoring/yearning-alerts.yml) 包含应用/引擎不可抓取、引擎通道不可用、引擎失败率、工单失败、查询失败率、审计写入失败和频繁鉴权拒绝。阈值是起始值，应依据真实流量调整。规则需要 Prometheus 加载，并配置 Alertmanager 收件通道后才能发送通知；放入仓库不会自动产生告警。

部署监控前执行：

```sh
promtool check config monitoring/prometheus.yml
promtool check rules monitoring/yearning-alerts.yml
promtool test rules monitoring/yearning-alerts.test.yml
```

[规则回归用例](../monitoring/yearning-alerts.test.yml) 覆盖全部 8 条告警的触发前、触发及恢复状态，以及失败率恰好为 10%、低流量和鉴权拒绝阈值。两个审计失败计数器分别验证。

验证抓取目标 UP、规则加载无错误后，在隔离环境模拟引擎不可用与审计写入失败，确认告警从 pending → firing → resolved 且通知实际送达。不要在生产环境伪造计数或关闭数据源来测试。

`yearning_engine_healthy` 仅反映最近一次引擎调用，空闲期间可能陈旧，因此配置了独立引擎抓取告警。计数器随进程重启清零，`increase` 需要有效的前后采样，首次样本前的单次失败不能保证触发，应同时查看应用即时日志告警。引擎提供准入活动数、队列深度、拒绝数、等待/执行 P95/P99、socket 和 SQL 池利用率，以及共享控制日志的可用性和 unknown 占用。分位数不能跨实例相加，共享日志 gauge 也不能对副本求和；名称和边界见[并发治理指标](engine-refactor/concurrency-design.md#指标与验证入口)。当前未提供分布式 trace。
