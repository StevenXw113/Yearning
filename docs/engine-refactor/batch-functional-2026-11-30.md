# 批量工单真实数据源功能测试

> 状态：验收记录（仅适用于本次代码与环境）。当前行为与后续证据见[专题索引](README.md)；本文中的待办、进程和部署状态保留当时语义。

测试日期：2026-11-30（Asia/Shanghai）。基线提交 `758c8e5`，叠加本次批量工单修复。

最终真实数据源检查 **63/63 通过**，包含逐条审批确认；前端 **18 个文件、122 项测试通过**，其中新增批量工单组件测试 7 项。相关 Go 测试、独立真实 HTTP 回归、前端类型检查、ESLint 和生产构建通过。

## 环境与数据保留

测试使用真实路由、认证、权限、元数据、审批流和执行引擎。元数据库沿用此前授权的连接配置，测试数据源、账户、权限组及工单均使用独立 FT 标识。测试实例关闭消息通知和共享后台调度，不修改全局配置。

| 服务 | 地址或标识 |
| --- | --- |
| 当前源码测试应用 | `127.0.0.1:18003` |
| 当前源码独立测试引擎 | `127.0.0.1:23309`，启用 RPC 认证 |
| MySQL | `127.0.0.1:13308`，`native_audit` |
| PostgreSQL | `127.0.0.1:15433`，`postgres` 数据库，`native_audit` schema |
| MongoDB | 此前授权的真实源；库 `yearning_ft_20261130_b8b83473` |
| Redis | `127.0.0.1:16380`，DB 0 |
| 最终测试标识 | `FT-Batch-20261130-4fac5ec8` |
| SQL 表前缀 | `ftb_4fac5ec8` |
| MongoDB 集合 | `batch_4fac5ec8` |
| Redis 键前缀 | `yearning:ft:479ca9f7:batch:4fac5ec8:` |

最终测试数据源 ID 为 `ftb-4fac5ec8-0` 至 `ftb-4fac5ec8-3`，依次为 MySQL、PostgreSQL、MongoDB、Redis。开发、审批、无关用户分别为 `ftb_4fac5ec8_dev`、`ftb_4fac5ec8_dba`、`ftb_4fac5ec8_other`。测试账户口令保存在忽略目录的原授权文件中，报告不包含凭据。

所有测试实例、业务测试表/键/集合、测试工单、执行明细和审批数据保留。MongoDB 特批删除仅针对本次新建的一次性集合，删除效果本身就是该项断言。50 条边界批次保留为已撤回状态，其余失败、待执行状态也作为测试证据保留。

## 覆盖结果

| 场景 | 核对内容 | 结果 |
| --- | --- | --- |
| 身份和权限 | 四类账户真实登录；匿名、无源权限、无关用户查询/执行、提交者自行审批被拒绝 | 通过 |
| 参数边界 | 空明细、缺源、缺库、空命令、不存在的数据源/批次、缺批次号 | 通过 |
| 整批预检 | 第二条为无效 Redis 命令时整批拒绝，元数据库没有部分子工单 | 通过 |
| 数量边界 | 50 条接受并完整保留，51 条拒绝且不落库 | 通过 |
| 工单元数据 | 批次号、子编号顺序、group_key、事务模式及文件名净化 | 通过 |
| 混合四引擎批次 | 提交后均处于审核中；逐条审批后均等待人工执行 | 通过 |
| 真实执行效果 | MySQL、PostgreSQL 行值、MongoDB 文档值、Redis 键值全部直接核对 | 通过 |
| 重复执行 | 已完成批次再次执行，不重复改变真实源数据 | 通过 |
| 执行留痕 | 四种引擎均产生执行明细 | 通过 |
| 失败中止 | Redis WRONGTYPE 后后续子工单保持待执行，真实源中后续键不存在 | 通过 |
| 失败重放 | 再次执行仍停在失败子工单，状态保持 `1,4,5` | 通过 |
| 单工单事务回滚 | MySQL、PostgreSQL 先更新再触发重复主键，整条子工单回滚；后续子工单不执行 | 通过 |
| 六路并发成功批次 | MySQL、PostgreSQL 各只增加一次 | 通过 |
| 六路并发失败批次 | MySQL 延迟执行后失败并回滚；后续 Redis 命令始终不执行 | 通过 |
| 混合审批状态 | 已批准项执行，驳回、撤回和审核中项不执行 | 通过 |
| MongoDB 高危特批 | 普通审批通过后仍阻止 drop；DBA 特批后实际删除一次性集合 | 通过 |
| DDL | MySQL、PostgreSQL 实际建表，工单均完成 | 通过 |
| 项目分页 | 按一个项目分页时返回该项目完整子工单 | 通过 |

四引擎混合批次为 `198`；50 条边界批次为 `205`；失败中止为 `255`；MySQL/PostgreSQL 回滚为 `258`、`260`；并发成功为 `262`；并发失败为 `264`；混合状态为 `266`；MongoDB 特批为 `270`；DDL 为 `271`、`272`。独立失败重放回归批次为 `202`。

## 发现并修复的问题

1. **失败批次重放越过失败项。** 旧实现对所有非待执行状态直接跳过，第一次得到 `1,4,5` 后，再次执行变成 `1,4,1`，后续命令真实生效。修复为每条执行前重新读取状态，遇到失败或执行中即停止；抢占失败也停止，防止并发会话越过前序工单。异步 OSC 启动后暂停该批次，待其完成后再继续。
2. **提交被拒绝仍显示成功。** 前端现在检查业务状态码，失败时保留后端原因，不把空 payload 当作批次号。
3. **执行结果被刷新清空。** 执行后刷新子工单状态时保留本次执行结果；执行请求被拒绝时显示业务错误。
4. **状态 3 文案错误。** 由“等待定时执行”修正为“执行中”。

新增组件测试先在旧实现上出现 4 项失败，修复后 7 项全部通过。真实 HTTP 回归 `TestBatchFailureReplayLive` 在旧测试实例上复现第二次执行越过失败项，修复后通过，并直接确认后续 Redis 键不存在。

## 证据及复现

忽略目录 `.tmpgotest/batch-functional/` 保存测试程序、配置、二进制、PID、日志和数据清单：

- `initial-state.json`、`initial-run.log`：原始缺陷复现。
- `legacy-engine-state.json`、`legacy-engine-results.json`、`current-run.log`：旧测试引擎的隔离排查。
- `state.json`、`latest-run.log`、`results.json`：当前应用及当前引擎的完整真实源测试。
- `final-results.json`：最终 63 项验证结果。

两项测试环境问题已经与产品缺陷区分：此前保留的 12:51 引擎二进制在连续 PostgreSQL 执行中出现连接池已关闭，最终改用当前源码独立构建；最后一项 PostgreSQL DDL 的初始检查未限定 schema，校验连接回收后误查默认 schema。显式查询 `information_schema.tables` 确认 `native_audit.ftb_4fac5ec8_ddl` 存在、工单 `272` 状态为成功。原始误报仍保留，最终结果包含这次独立复核。测试脚本也已改用限定 schema 的表检查。

独立回归可在已保留的实例上重复执行，每次创建独立测试键和工单：

```powershell
$env:GOCACHE='C:/hub/Yearning/.tmpgotest/redis-functional/go-cache'
$env:YEARNING_BATCH_TEST_URL='http://127.0.0.1:18003'
$env:YEARNING_BATCH_TEST_STATE='C:/hub/Yearning/.tmpgotest/batch-functional/state.json'
$env:YEARNING_BATCH_TEST_ACCOUNTS='C:/hub/Yearning/.tmpgotest/redis-functional/accounts.json'
$env:YEARNING_BATCH_TEST_REDIS='127.0.0.1:16380'
go test ./src/handler/order/audit -run '^TestBatchFailureReplayLive$' -count=1 -v
```

常规验证：

```powershell
go test ./src/handler/order/audit ./src/handler/personal ./src/handler/common -count=1
Set-Location front
pnpm exec vitest run
pnpm exec vue-tsc --noEmit
pnpm exec eslint src/views/apply/batch.vue src/views/apply/__tests__/batch.test.ts
pnpm build
```

## 验证边界

本次未运行大表 gh-ost 在线变更、真实定时调度、通知发送、浏览器人工交互及生产负载测试。OSC 的暂停分支为代码修正，尚未以真实大表执行覆盖；前端交互由 Vue 组件测试覆盖。测试实例的通知和后台调度关闭，避免影响共享环境。

事务模式作用于每条子工单，不提供跨数据源的分布式事务；前序子工单已成功时，后序失败不会撤销前序已提交结果。本次修复在专用测试实例生效，主服务未重新部署，代码尚未提交或推送。
