# Redis 真实数据源功能测试

> 状态：验收记录（仅适用于本次代码与环境）。当前行为与后续证据见[专题索引](README.md)；本文中的待办、进程和部署状态保留当时语义。

日期：2026-11-30，Windows 本地。使用真实 Redis 7.4.0 便携版，不使用 mock/miniredis 代替数据库。保留已有 MongoDB 测试环境及数据，未迁移元数据库、未更新主应用部署。

## 结果

功能验收最终汇总 **88 个断言通过，0 个失败**，覆盖实际 HTTP/WebSocket、ACL 认证、数据源管理、查询审批、审核规则、工单审批执行、审计与恢复候选。另已验证 Redis 持久化重启后的凭据重连、保留数据、DB2 数据和 AOF 状态。

| 完整回归套件 | 通过包数 | 顶层测试通过 | 子测试通过 | 测试跳过 | 失败 |
| --- | ---: | ---: | ---: | ---: | ---: |
| engine | 14 | 282 | 380 | 3 | 0 |
| 应用 | 20 | 172 | 368 | 6 | 0 |

命令均为 `go test -mod=readonly ./... -json -count=1 -timeout=10m`。引擎设置 `YEARNING_REDIS_TEST_ADDR=127.0.0.1:16380`，应用设置 `REDIS_TEST_ADDR=127.0.0.1:16380`。顶层测试和子测试分别计数，包含有子测试的父测试；无测试包不计入通过包数。

`TestRedisLuaIntegration`、`TestRedisLiveIntegration`、`TestRedisQueryIntegration` 均实际通过。跳过项属于未配置的 MongoDB/MySQL/归档等测试条件，不是 Redis 真实入口；完整日志保留具体跳过原因。最终构建与应用回归使用工作区内独立 GOCACHE，解决系统缓存目录的沙箱写权限限制。

## 发现并修复

1. **元数据接口遗漏数据源权限校验。** 无权限账号可读取 Redis 库名及键名，持有其他数据源查询审批的账号可读取键详情。真实请求和4个处理器回归用例均先复现，再修复：库/键列表校验查询权限；键详情同时校验数据源权限及审批绑定。真实复测确认正常授权用户仍能读取元数据。
2. **敏感值脱敏不完整。** 有界 HMGET 真实返回敏感字段原值；进一步复现 HGET 字段、敏感键的 hash/list/set/zset 返回路径。补齐统一结果转换中的键名和 hash 字段判断，8个形态回归用例由失败转为通过；真实 WebSocket 复测 HGET/HMGET、LRANGE、SSCAN、ZSCAN、HSCAN 均无敏感值泄漏，普通 hash 字段保持可读。

代码：`src/handler/personal/query.go`、`src/handler/personal/redis.go`。回归：`redis_metadata_auth_test.go`、`redis_masking_test.go`。

## 实测范围

| 路径 | 验证内容 |
| --- | --- |
| 数据源 | ACL认证、错误密码拒绝、创建、加密保存、空密码编辑保留凭据、保存后重连、列表不返回密码 |
| 元数据 | DB0–DB15、键名抽样、类型/TTL/编码/预览建议、不存在键、无权限拒绝、跨源审批拒绝 |
| 查询 | string/hash/list/set/zset/stream、缺失值、多键读取、DB2隔离、游标、敏感键及字段脱敏、审计落库 |
| 查询拒绝 | 写命令、清库、脚本、KEYS、阻塞、订阅、越界前缀/DB、错误参数/类型、超行数预算、无边界集合读取 |
| 规则 | 预计影响键数、最大写键数、单值大小、error/warn/observe、执行时读取最新规则 |
| 工单 | 非审批人拒绝、审批自动执行、SET NX确认零影响、重复审批拒绝、手动等待/执行、拒绝/撤回无写入 |
| 真实变更 | string/hash/list/set/zset、TTL、删除；Redis值和持久化影响键数交叉核对 |
| 恢复 | 应用返回恢复候选并绑定source/db/order/manual approval；引擎验证二进制DUMP、绝对到期时间、冲突检测及测试键人工回放 |
| 快照边界 | 1000/1001键、10000/10001元素、1 MiB单值、16 MiB总量、写后预算失败partial、stream/COPY及hash字段过期拒绝 |
| 持久化 | SHUTDOWN SAVE后重启，AOF加载成功，认证用户、15个DB0键和DB2数据可用，TTL保持到期属性 |

查询预算主动拒绝无边界 HGETALL/SMEMBERS，验收改用 HMGET/SSCAN。审核接口按实际返回的级别和错误说明检查。首轮预期偏差和失败日志原样保留；最终88项由原始通过项及有对应真实复测证据的修正/新增项组成。

恢复候选不是自动回滚API。应用层验证其可见性与身份绑定；引擎显式回放仅作用于测试专属键，不能视为应用具有原子自动恢复审批执行功能。

## 保留环境

| 资源 | 地址/标识 |
| --- | --- |
| Redis | `127.0.0.1:16380`，7.4.0 standalone，protected-mode=yes，仅回环监听 |
| 当前源码测试应用 | `http://127.0.0.1:18002` |
| 测试引擎 | `127.0.0.1:23308`，启用共享令牌 |
| 数据源 | `FT-Redis-20261130-479ca9f7`，source_id=`vJcj` |
| 数据 | 前缀`yearning:ft:479ca9f7:`，DB0/DB2 |
| 元数据夹具 | 规则集6、工作流3、工单49–61、专属ftr_账号及权限组 |
| 本地目录 | `C:\hub\Yearning\.tmpgotest\redis-functional` |
| 持久化 | `data\dump.rdb`、`data\appendonlydir`；AOF everysec及RDB |
| 凭据 | `users.acl`保存ACL密码哈希；验收账号与Redis凭据见本地`ACCESS.md` |

测试应用使用实际路由及当前构建前端，关闭邮件/外部通知，不启用后台定时任务或迁移。元数据复用现有MySQL，夹具有FT标识；自动分配权限后仅对新测试数据源收紧到专属组，保留其他数据源权限。未执行FLUSHDB/FLUSHALL或删除其他数据。

`start-current.ps1`用于启动这三个测试组件，端口占用时跳过以保护已有进程。初轮18001测试应用由高权限进程持有；停止/替换操作的自动权限审核超时，操作未执行，旧进程仍保留。后续验收与复查使用已修复的18002实例。主应用8000、Mongo测试应用18000及其引擎23307保持原状。

已有前端对用户名admin的管理菜单显示限制仍存在；测试超级管理员通过真实管理API验收。开发/审批账号可手工复查工作流。凭据不写入本报告，临时运行目录不提交。

## 证据

均位于`.tmpgotest/redis-functional/`：

- `results.json`：最终88项；同份结果保留在Redis专属`test_results`键。
- `initial-results.json`、`initial-functional-tests.log`：首轮证据。
- `retest-before-masking.log`、`retest-final.log`：脱敏修复前后真实请求。
- `access-probe-before.json`、`access-probe.json`：权限修复前后请求。
- `auth-regression-before.log`、`masking-before.log`、`focused-after.log`：定向回归失败和通过证据。
- `engine-tests.jsonl`、`app-tests-final.jsonl`、`test-summary.json`：最终完整Go回归。
- `persistence.log`、`redis-restarted.out.log`：重启后认证重连和AOF加载证据。

首次重启ACL使用相对路径，Redis切换数据目录后找不到文件；已改为配置中的绝对路径，重启和认证重连通过。该部署配置问题未计为应用缺陷。

## 边界

未验证Linux发行版、Cluster/Sentinel、TLS、主从切换、断网、并发负载、race或浏览器点击全流程；不将本地单机结果扩展到这些场景。MongoDB实测以独立MongoDB报告为准。
