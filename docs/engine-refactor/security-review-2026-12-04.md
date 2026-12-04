# 安全审查、测试与可观测性验收

状态：本次代码修复与本地验证记录；部署受阻，告警尚未接入。日期：2026-12-04。

## 范围与结论

基线为 `dev` 分支 `ac4d931`，验证对象是该基线上的本轮未提交工作区。覆盖主应用 `src/`、引擎 `engine/` 以及相关测试和监控配置，重点检查 SQL 注入、对象授权、错误和日志泄露、并发计数与核心执行路径的可观测性。已有图谱只用于定位，结论以源码和测试为准。

本轮前已存在的并发治理设计和图谱产物保留；[并发治理方案](concurrency-design.md) 尚未实施，不能算作本次修复成果。这不是完整渗透测试或依赖漏洞扫描，测试通过也不意味着所有风险消除。

## 已修复的问题

优先级用于安排修复，不是经过外部评估的漏洞评级。

| 优先级 | 问题与原有影响 | 本次修复及入口 |
| --- | --- | --- |
| 高 | 查询工单审批未在更新时同时约束审批人和待审批状态，可能修改他人工单或覆盖终态 | [查询审批](../../src/handler/order/query/query.go) 改为单次带身份、状态条件的更新，检查数据库错误和影响行数；清理空申请也限定当前用户 |
| 高 | 数据源元数据、AI 辅助接口及部分查询入口的权限检查不一致，数据库出错时可能继续执行 | [查询授权](../../src/handler/personal/query.go)、[MongoDB](../../src/handler/personal/mongo.go)、[Redis](../../src/handler/personal/redis.go)、[AI 辅助](../../src/handler/fetch/impl.go) 统一在读取元数据、调用 AI 或执行前校验来源权限；失败默认拒绝，WS 每条命令重新核对 |
| 高 | 评论写入缺少工单对象权限约束，客户端可提交作者字段 | [评论入口](../../src/handler/fetch/fetch.go) 先验证工单权限，作者取当前登录用户，并检查写入结果 |
| 高 | MySQL TLS 配置存在降级及不完整配置处理问题 | [引擎连接](../../engine/internal/server/mysql_tls.go) 和[主应用连接](../../src/model/db.go) 严格配置证书、CA、主机名及 TLS 版本，配置无效时拒绝；binlog 使用相同严格连接配置 |
| 中 | 客户端可绑定列表排序片段，形成管理员可达的动态 ORDER BY 注入面 | [分页参数](../../src/handler/common/types.go) 的排序字段改为私有，只允许服务端设置；该入口不是匿名访问入口 |
| 中 | 审批人使用模糊匹配，用户名存在前缀碰撞 | [审批列表条件](../../src/handler/common/expr.go) 改为精确匹配 |
| 中 | GORM、HTTP、引擎连接和代理错误可能包含 SQL、参数、连接串或响应正文 | [安全 GORM 日志](../../src/model/safe_logger.go)、[HTTP 中间件](../../src/lib/observability/http.go)、[引擎客户端](../../src/lib/calls/client.go)、[引擎响应](../../engine/internal/server/http.go) 使用固定事件和安全错误；不记录原始 SQL、凭据、URL 查询串或原始内部错误 |
| 中 | 查询允许锁定读取，执行事务未显式只读 | [查询检查](../../engine/internal/server/query_sql.go) 拒绝锁定读取语句；[执行器](../../src/handler/personal/impl.go) 为 MySQL/PostgreSQL 使用只读事务，保留资源释放检查 |
| 中 | 引擎 HTTP 输入边界和 TLS 启动校验不足 | 单个 JSON 值后要求 EOF，维持请求体上限，配置读取超时；配置任一服务端 TLS 字段时必须完整有效，错误不回显证书路径 |
| 中 | 指标首次标签注册可能丢计数，主应用标签表存在并发访问问题 | 主应用指标加互斥保护，引擎使用 `LoadOrStore`；连接池并发创建失败方关闭未使用池 |

查询和工单执行、OSC 起止、审计持久化失败增加固定事件、结果和耗时。查询与工单持久化失败分别计数；详细指标、日志边界及部署方式统一见[可观测性说明](../OBSERVABILITY.md)。

## 测试及复验

以下结果来自主应用和引擎分别执行 `go test ./... -count=3 -shuffle=on -json`。正常、异常、并发用例随全套测试重复三轮；不是只跑正常输入。

| 模块 | 通过包数 | 唯一通过 case/subcase | 三轮通过事件 | 唯一跳过 case/subcase | 失败事件 |
| --- | ---: | ---: | ---: | ---: | ---: |
| 主应用 | 23 | 685 | 2055 | 9 | 0 |
| 引擎 | 19 | 769 | 2307 | 12 | 0 |

统计包含父测试与子测试，不能当作独立测试函数或漏洞数量。主应用有 27 次跳过事件，引擎有 36 次跳过事件。原始 JSON 保存在本地 `.tmpgotest/security-root-tests.json` 和 `.tmpgotest/security-engine-tests.json`，不随公开文档分发。

| 类别 | 本次重点覆盖 |
| --- | --- |
| 正常输入 | 合法审批、授权元数据访问、只读查询、严格 TLS 成功握手、HTTP 响应与指标导出 |
| 异常输入 | 他人工单、终态审批、数据库授权查询失败、非法 schema、事务启动和查询失败、迭代行错误、取消请求、恶意代理正文、错误 CA/主机名/客户端证书、不完整 TLS、非法或尾随 JSON、内部 500/panic 脱敏 |
| 并发 | 32 并发查询的事务和连接释放、32 并发执行失败不重试、32 并发连接池复用、并发计数和抓取、128 并发首次标签注册反复验证；见相应测试中的精确计数断言 |

安全日志测试使用 canary 内容检查 SQL、密码、令牌、URL 和原始错误不进入被测日志路径；中间件还覆盖 gzip、Flush、重复写及真实 WebSocket 升级。对引擎客户端错误和内部 500 的新增回归测试，先观察原实现失败，再验证修复通过。

主应用与引擎的 `go vet ./...` 均退出 0，Windows 二进制均构建成功，产物保存在本地 `.tmpgotest/security-review-build/`。`git diff --check` 通过。

### 未完成的验证

- Race 检测实际尝试过：默认环境提示需要 cgo，启用 cgo 后因缺少 gcc 无法运行。因此并发用例通过，**不代表 race 检测通过**。
- 真实数据源集成测试未配置本轮所需变量，部分用例主动跳过；未宣称真实数据库全面回归或生产吞吐压测通过。本次本地 TLS 握手测试不依赖这些真实源。
- 主应用跳过项：`TestAcquireInstanceLock`、`TestArchiveOnce`、`TestBatchFailureReplayLive`、`TestMongoCommandIntegration`、`TestMongoLiveMetadata`、`TestMongoLiveMetadataAdapter`、`TestPostgreSQLFunctionalLive`、`TestRedisQueryIntegration`、`TestRunMasksEveryType`。
- 引擎跳过项：`TestCheckAffectRowLimitOnEstimate`、`TestCheckDorisMixedOrderRoutesPerStatement`、`TestCheckSyntaxError`、`TestEngineHTTPWire`、`TestExecuteRollbackIntegration`、`TestMongoLiveIntegration`、`TestNativeAudit/mysql`、`TestNativeAudit/postgres`、`TestQuerySplitAndInsulate`、`TestRedisLiveIntegration`、`TestRedisLuaIntegration`、`TestRollbackBuilder`。

复验命令（PowerShell，先在仓库根目录执行，再进入 `engine/` 重复测试与 vet）：

```powershell
$env:GOCACHE = Join-Path (Get-Location) '.tmpgotest/cache'
go test ./... -count=3 -shuffle=on
go vet ./...
Push-Location engine
try {
    go test ./... -count=3 -shuffle=on
    go vet ./...
} finally {
    Pop-Location
}
```

配置可用真实源及 C 编译器后，应分别补跑被跳过的集成测试和 `go test -race ./...`；不得把历史真实源验收结果代替本轮结果。

## 可观测性验收

新增 HTTP 请求、鉴权拒绝、查询执行及耗时、查询与工单审计写入失败指标；保留并修正原有工单执行与引擎通道指标。标签使用固定路由模板和有限分类，不使用 SQL、用户输入或连接串。时长导出为 count/sum/max，不能据此计算 p95/p99。

[Prometheus 抓取示例](../../monitoring/prometheus.yml) 和[告警规则](../../monitoring/yearning-alerts.yml) 包含 8 条告警：应用不可抓取、引擎不可抓取、引擎通道不可用、引擎错误率、工单执行失败、审计写入失败、查询错误率、频繁鉴权拒绝。

两份 YAML 已通过语法解析。当前没有 promtool，尚未验证 PromQL 规则加载、真实抓取、告警状态变化或通知送达，也未部署 Prometheus/Alertmanager。规则文件存在不等于告警已生效。HTTP 200 中的业务拒绝、WS 消息鉴权、异步 OSC 等边界见可观测性说明；尚无分布式 trace。

## 尚未解决的风险

| 优先级 | 风险与后续要求 |
| --- | --- |
| 高 | 当前结果按返回列名脱敏，`SELECT email AS visible` 或表达式可能绕过；协议没有完整来源列元数据，视图与函数更难可靠追踪。必须结合源库列权限、脱敏视图及最小权限账号；不能把当前字段脱敏当成安全隔离。此轮没有用不可靠正则假装解决 |
| 高 | [gh-ost 执行器](../../src/handler/order/audit/osc.go) 仍通过 argv 传密码，同机有权读取进程参数者可见；stdout/stderr 尾部仍进入受工单权限控制的 `osc_info`。需要按实际部署版本验证凭据交付方式，并将进度输出改为白名单；本轮只移除了相关通用日志中的原始错误，没有解决进程参数和面板原始输出风险 |
| 中 | 只读语句及事务不能证明函数完全无副作用，例如会话锁或带额外权限的函数。仍需源库账号最小权限与函数权限限制 |
| 中 | 当前授权粒度主要为数据源，没有完整 schema/table ACL。权限缓存为进程内 30 秒 TTL，普通写路径主动失效，但跨实例传播及加载/失效竞态未解决，不能宣称瞬时撤权 |
| 中 | 连接池及主应用 TLS 注册没有淘汰机制，凭据轮换会产生新条目；并发治理、资源预算和生产压测仍待实施 |

历史日志未清洗，未进行依赖漏洞扫描或完整渗透测试。工单中的原始 SQL、查询结果及回滚 SQL 仍是受权限控制的业务审计数据，通用日志脱敏不表示这些数据已经删除。

## 部署及保留资源

遵循修改后部署的既有要求，已执行部署预检。元数据库 TCP 可连接，但未能完成 MySQL 握手；检查执行中工单时出现 `unexpected EOF` / `invalid connection`，无法完成必要备份和上线前检查。

检查时主应用 8000 端口未监听，旧 PID 对应主应用已经不在；本轮没有停止该进程。主引擎仍在运行，本轮没有替换运行实例，也没有部分更新引擎。新二进制已构建，恢复元数据库后需重新预检和部署，不能宣称本轮已生效。

保留既有测试实例、数据及配置，没有重置、删除或覆盖。凭据、令牌和真实数据库地址不写入本报告。本轮未提交或推送代码。
