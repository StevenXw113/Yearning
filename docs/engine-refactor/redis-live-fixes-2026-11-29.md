# 审查修复与本地真实 Redis 验证

> 状态：验收记录（仅适用于本次代码与环境）。当前行为与后续证据见[专题索引](README.md)；本文中的待办、进程和部署状态保留当时语义。

日期：2026-11-29（Asia/Shanghai）。分支：feat/redis-rules。基线：e322a214177ec494b173a225df5e8914ebf6915d。保留工作区已有重构及 bin/，本轮未提交或推送代码。

## 修复内容

| 问题 | 修复 | 回归证据 |
| --- | --- | --- |
| MongoDB 恢复将小 int64 转成 int32 | mustJSON 使用 canonical Extended JSON | 离线三条恢复路径共12个类型用例，修复前10个失败、修复后全部通过；真实 RecoveryPreservesBSONInt64 通过 |
| 活动工单 /fetch/roll 丢失 recovery_plan | 同时读取 sql、recovery_plan，保持 id 升序 | 认证处理器测试覆盖 plan-only、旧 MySQL SQL、混合记录及顺序 |
| COPY 仅校验目的键，stream 源可先写入后报错 | 在同一个 WATCH 内先用有预算的快照校验只读源；恢复计划仍仅包含写目标 | 失败回归先复现提交1次/partial；修复后为 not_started/已知0，无恢复候选；真实不存在/已存在目的键均保持原数据和 TTL |
| 检测预计键数在主服务及 UI 丢失 | 保留 affected、affected_known、affect_unit；检测表明确显示“预计影响 2 个键” | 转换 JSON、认证 HTTP 处理器及真实引擎 Check 均保留 MSET 的预计2键；MySQL旧影响数保持，执行未知数量仍显示未知 |
| 真实验证补充：带字段级过期的 hash 被放行 | Lua 检查 HPEXPIRETIME 能力及字段过期，未支持的过期元数据在写入前拒绝 | Redis7.4 实际创建字段过期，先复现 COPY 成功；修复后 COPY、原键 HSET 均拒绝，原字段与目的键保持不变 |

源键校验和写目标快照分别受预算限制；只读源不进入恢复计划。hash 元数据检查需要相应 Redis 只读命令权限，查询失败会停止写入。

## 临时实例

本机无可用 Docker/WSL Redis，使用 redis-windows/redis-windows 发布方的固定版本7.4.0、Windows x64 MSYS2便携包运行真实服务，非 mock 或 miniredis。发布页：<https://github.com/redis-windows/redis-windows/releases/tag/7.4.0>。

下载包 SHA256：`50BB759300A33EB3E5631F315E7BC6D78B5D6CFD772DCD2AE6AB6C7AB23FA85B`，用于记录本轮包身份。

配置仅监听 `127.0.0.1:16379`，protected-mode=yes，save为空，appendonly=no，不注册系统服务。实例版本输出及 INFO 均为7.4.0。Lua测试使用 DB0，完整引擎测试使用 DB0/DB2；键名包含随机前缀，按登记的完整键名清理，不执行 FLUSH 或通配符删除。

## 真实验证

| 路径 | 已验证行为 |
| --- | --- |
| engine/internal/rediscmd/exec_integration_test.go | string/list/set/hash/zset、二进制 DUMP、WATCH/EXEC 内原子后镜像、只读恢复冲突检查 |
| 默认键数 | 1001键命令写前拒绝且实际0键；1000键允许，确认影响1000 |
| 默认元素数 | 10000元素快照通过；10001元素的 DEL 在写前拒绝，列表仍10001元素 |
| 默认单值字节 | 1 MiB可压缩字符串通过；增加1字节后写前拒绝，原长度保持；DUMP序列化值也单独受1 MiB上限约束 |
| 默认总字节 | 15个各512 KiB不可压缩值的快照通过；17个值累计原值及DUMP超过16 MiB，DEL写前拒绝且17键仍存在 |
| 收紧预算 | 集合元素数、逐值、DUMP、跨键总字节的更小预算拒绝路径通过 |
| 绝对过期时间 | PEXPIRETIME 保存与 KEEPTTL 后镜像一致；COPY 保持源和目标的绝对到期时间 |
| 人工恢复候选 | 在专属测试键显式回放 RESTORE REPLACE ABSTTL，二进制值和原到期时间一致；恢复后旧后镜像不再通过验证 |
| 条件写入/部分结果 | SET NX/XX及已存在目的键COPY的未执行分支确认影响0；写入成功但后镜像超限，返回partial/影响数未知，实际新值保留 |
| 不支持类型/元数据 | stream源COPY和带字段级过期hash在提交前拒绝；目的键原数据、TTL及源字段保持 |
| engine/internal/server/redis_live_test.go | 共用当前契约 standalone 连接、Engine.Check/Exec、MSET预计2→真实2→重复0、db2隔离、最新规则限制1键时拒绝2键、恢复计划身份/库/工单/manual绑定 |

真实 MongoDB8.3.7同时重新执行完整引擎套件，7个直接子用例及2个限额子用例全部通过，包括 CRUD恢复、int64类型、部分写入、影响数、1000/1001文档、16 MiB、索引DDL、库内临时用户授权与撤权。测试库 `yearning_it_6b0b84712ec08ffdd7c906b9` 清理成功，临时用户已删除。原始失败及问题追踪保留在 [MongoDB报告](mongodb-live-review-2026-11-29.md)。

## 命令与结果

| 目录 | 命令 | 结果 |
| --- | --- | --- |
| 根目录 | go test -mod=readonly ./... -count=1 | 通过 |
| 根目录 | go test -mod=readonly ./src/handler/fetch -count=1 | 转换链路新增断言后通过 |
| engine | go test -mod=readonly ./... -count=1，设置 YEARNING_REDIS_TEST_ADDR | 通过，包含两个真实Redis入口；Mongo真实入口未配置时跳过 |
| engine | go test ./internal/server -run '^TestMongoLiveIntegration$' -v -count=1，设置 Mongo 环境变量及写入/用户开关 | 真实Mongo完整回归通过 |
| engine | go test ./internal/rediscmd -run '^TestRedisLuaIntegration$' -v -count=1 | 真实Redis Lua及默认预算通过；新增RESTORE用例亦定向通过 |
| engine | go test ./internal/server -run '^TestRedisLive' -count=1 -v | 真实Redis引擎链路通过；未配置地址时明确跳过 |
| front | pnpm test -- --run | 12个文件、82项通过 |
| front | pnpm run build | vue-tsc及生产构建通过 |
| 根目录 | git diff --check，允许仓库CRLF | 通过 |

Vite现有配置加载、组件重名和大chunk提示仍存在；happy-dom在净化测试中拒绝恶意iframe并输出DOMException，测试通过。没有新增依赖。

## 修复复核

主线程按方案及真实结果检查四项修复和MySQL兼容；独立只读审查核对相关生产代码、调用链和测试，未发现新增阻塞问题或可复现未解决缺陷。独立审查没有运行数据库操作，真实验证证据来自上述测试。Redis7.0的字段过期命令缺失分支仅静态核对，未声称已做多版本实测。

## 验证边界

本次为本地Windows便携版本单机验证，不代表Linux、原生Cluster、云服务或代理兼容认证。proxy写入仍拒绝。MongoDB快照与写入仍非事务，Redis预算仍不是服务端内存或执行时间的硬上限。恢复候选需人工核查；测试中的显式回放没有新增自动恢复审批或执行API，独立检查后执行也不构成并发安全恢复。

未修改运行中的Yearning部署，未对真实元数据库执行迁移或验证审批页面端到端流程；未做race、负载、断网或选主故障注入。

## 清理

测试结束后DB0及DB2的DBSIZE均为0，INFO keyspace为空。核对自有进程路径和PID后执行SHUTDOWN NOSAVE，进程退出并确认127.0.0.1:16379关闭。临时下载包、配置、日志和运行时目录均已删除，未留下系统服务或持久化数据。
