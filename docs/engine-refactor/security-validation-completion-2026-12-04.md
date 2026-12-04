# 安全验证收尾与实际监控验收

日期：2026-12-04。对象：`dev` 分支 `ac4d931` 基线上的当前未提交工作区。承接[风险修复与真实源复验](security-followup-2026-12-04.md)；本记录补充后续发现、修复和最终验证，不覆盖前轮的失败或跳过事实。

## 本轮新发现与修复

| 问题 | 复现与处理 |
| --- | --- |
| OSC 执行结果未知时可以回落普通 MySQL 重试 | 现有 `TestOSCStructuredEvidenceCannotFallbackToMySQLEngine` 实测失败：每个场景有 16 次请求到达普通执行器。执行入口和重试/跳过入口现在拒绝带 `execution_state` 或 `attempt_state` 的 MySQL 历史记录；读取记录失败也禁止派发。旧 MySQL 按已执行前缀续执行的记录没有这些字段，回归确认仍可用 |
| Prometheus 告警恢复用例时序错误 | `0x3` 包含四个零样本，故障覆盖第 1–4 分钟；原测试在第 4 分钟断言恢复，promtool 实际失败。三条可用性告警的恢复断言改为第 5 分钟，告警表达式和等待时长未变 |
| 主应用及引擎耗时附加指标缺失元数据 | 实际 `/metrics` 经 `promtool check metrics` 检查失败：`_max` / `_last` 被视为缺少 HELP 的独立指标。保留 summary 的 count/sum，为 max/last 单独声明 HELP 和 gauge TYPE；新增回归先失败、修复后通过，最新运行实例通过 promtool 检查 |

真实 gh-ost 测试进一步核对：错误凭据退出后，元数据库保留 `unknown` 保护记录；普通 MySQL 重试及跳过均拒绝，源表没有增加 `never_added` 列。正常、双向 TLS 迁移、并发同单只派发一次及数据保留验证继续通过。

## 最终真实数据源回归

复用保留的真实 MySQL、PostgreSQL、MongoDB、Redis 和独立 MySQL 双向 TLS 实例。没有使用 mock 结果替代这些集成入口。原生安全边界、脱敏、权限撤销、连接轮换、归档、实例锁、批量工单、MongoDB/Redis 命令和 gh-ost 均随全套运行。测试库和测试数据保留。

| 模块 | 通过包 | 唯一通过 case/subcase | 三轮通过事件 | race 通过事件 | 失败 | 跳过 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 主应用 | 23 | 783 | 2349 | 783 | 0 | 0 |
| 引擎 | 20 | 886 | 2658 | 886 | 0 | 0 |

两个模块分别执行：

```text
go test -mod=readonly -p=2 ./... -json -shuffle=on -timeout=15m -count=3
go test -mod=readonly -p=2 ./... -json -shuffle=on -timeout=15m -race -count=1
```

数量包含父测试和子测试，不能视为独立测试函数数。正常回归的三轮和 race 的一轮分别统计，未混合累加。最终 race 使用 `CGO_ENABLED=1` 和 MinGW-w64 GCC 16.2.0，两个模块退出 0，无 `WARNING: DATA RACE`；它不构成对所有运行时序的证明。

最新主应用/引擎已更新到保留的 PostgreSQL 和批量工单隔离实例 18004 / 18003。另用 18014 的最新隔离应用和 23330 的引擎指标口进行监控验收。后台业务通知与调度关闭。

两模块 `go vet ./...`、Windows amd64 构建、Linux amd64/CGO=0 构建均退出 0；最终 `govulncheck -json ./...` 完整扫描均退出 0、零 finding。生产主应用、引擎和隔离应用构建产物均保留。

## 监控验收

Prometheus 3.16.0、Alertmanager 0.35.1 及 GCC 的下载包均通过官方发布资产 SHA256 校验后使用。监控仅监听 loopback，Prometheus 为 19090，Alertmanager 为 19093，本地通知接收器为 19094。

以下实际检查全部退出 0：仓库 Prometheus 配置、8 条告警规则、全部规则回归用例、隔离 Prometheus 配置、Alertmanager 配置、最新主应用和引擎的实际指标格式。Prometheus API 确认两个真实进程抓取状态为 UP，8 条规则均为 healthy。

实际通知链路验收通过，`monitoring/live-validation.json` 的最终状态为 `passed`：引擎不可抓取告警观察到 pending → firing → resolved；审计持久化失败告警没有配置等待时长，直接 firing，五分钟窗口结束后 resolved。本地接收器实际收到这两条告警各自的 firing 和 resolved 通知，Prometheus 中隔离故障告警最终为空。

故障注入使用独立指标夹具，未关闭业务数据库，也没有把夹具计数增加表述为实际元库审计写失败。应用持久化失败到计数器的连接由相应失败回归覆盖。其余六条规则的触发前、触发、恢复与阈值边界通过 promtool 规则回归验证，没有宣称逐条完成实际通知注入。

## 证据与保留资源

本地受限目录 `.tmpgotest/security-followup/` 保留：

- `root-repeat-completion.jsonl`、`engine-repeat-completion.jsonl` 与对应 summary：最终三轮真实源回归。
- `root-race-completion.jsonl`、`engine-race-completion.jsonl` 与对应 summary：最终 race。
- `osc-fallback-recheck.log`、`osc-fallback-fixed.log`：OSC 问题的修复前后结果。
- `root-completion-build-checks.json`、`engine-completion-build-checks.json`：vet、构建和漏洞扫描的命令与退出码。
- `monitoring/rule-checks.json`、各检查日志、`live-validation.json` 和 `webhooks.jsonl`：规则、抓取、告警与通知证据。
- `completion-evidence-manifest.json`：源码、监控配置和最终产物 SHA256，以及私有值精确检查摘要。
- `runtime-state.json`、`completion-runtime-state.json`、`monitoring/monitoring-services.json`：保留运行实例的 PID 和本地端口。

本轮以 11 个现有私有值精确检查 1102 个待公开候选文件，零命中；这不是完整历史秘密扫描。原始日志与凭据不加入公开报告。

## 外部阻塞与能力边界

主实例部署预检再次失败：原元数据库不能完成 MySQL 握手，返回 `unexpected EOF` / `invalid connection`，无法确认执行中工单或完成备份。未替换主实例；恢复连接后需重跑预检再部署。不能把隔离实例更新等同于主实例上线。

前轮风险清单中的脱敏绕过、查询/预检副作用、OSC 凭据和输出、权限缓存与连接池/TLS 轮换已有修复和真实源回归。本轮补上 OSC 回落重放和指标导出问题。仍保留以下产品及验收边界：

- 没有可用真实 Doris 源，Doris 实库验收未完成；Redis 集群、MongoDB 全拓扑和生产负载基准不在本次覆盖内。
- 数据源是当前授权粒度，源数据库账号仍需符合该范围；启用脱敏后保守隐藏全部结果值，不能证明安全的自定义函数、视图或定义会被拒绝。
- [并发治理设计](concurrency-design.md) 的统一调度、排队、整体结果预算和生产容量压测尚未整体实施；当前连接池上限不能被当作整个平台的并发/内存上限。
- 隔离监控本地通知验收不代表生产监控及外部收件通道已经部署。没有分布式 trace 或 p95/p99 时长直方图。
- 原有受权限控制的 SQL、结果和恢复数据保留；历史日志没有追溯清洗。

本轮未提交或推送代码，也不将测试及扫描通过描述为所有安全风险归零。
