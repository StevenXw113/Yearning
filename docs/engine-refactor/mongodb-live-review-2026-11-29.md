# 真实 MongoDB 验证与代码审查

> 状态：验收记录（仅适用于本次代码与环境）。当前行为与后续证据见[专题索引](README.md)；本文中的待办、进程和部署状态保留当时语义。

日期：2026-11-29（Asia/Shanghai）。分支：feat/redis-rules。审查基线：e322a214177ec494b173a225df5e8914ebf6915d，包含未提交的重构与新增文件，排除原有 bin/。

当前状态：用户随后授权修复，下文首次审查记录的4项P2均已修复。真实MongoDB完整套件已重新通过，原int64失败记录保留用于追踪；本地真实Redis及额外hash字段过期问题的修复证据见 [审查修复与真实Redis验证](redis-live-fixes-2026-11-29.md)。下文“失败”“尚未修复”“Redis未执行”均描述首次审查时状态。

## 真实连接与资源范围

按用户本轮追加授权，连接此前指定的副本集 10.41.152.14:27017、10.41.152.11:27017，replicaSet=cmgo-890wgnkx_0，authSource=admin。密码只通过测试进程环境传入，未写入测试源码或报告。独立 TCP 检查曾超时，后续 MongoDB 驱动已连接成功；服务端 buildInfo 返回版本 8.3.7，不以先前 TCP 超时作为最终结论。

写入全部限定在每轮新生成的 yearning_it_<随机24位ID> 数据库；权限测试只操作该随机库的临时用户及 read/readWrite 角色。使用已有凭据连接，不调整既有用户、角色或业务集合。真实测试入口：

- engine/internal/server/mongo_live_test.go：经当前契约数据源与 Engine.Exec 执行，不只是直接调用驱动。
- src/model/mongo_live_test.go：验证主服务 CoreDataSource 加密口令解密、共用连接与元数据路径。

测试库清理记录：

| 测试库 | 用途 | 结果 |
| --- | --- | --- |
| yearning_it_6b0b7ee57f26b3a7d7f10f20 | 第一轮 CRUD、影响数、快照、DDL、权限与恢复 | 清理成功；临时用户删除成功 |
| yearning_it_6b0b7f75a4da59acf46ad9a5 | 定向复现 BSON 类型变化 | 清理成功 |
| yearning_it_6b0b7febec3ed47dcb16f50c | 主服务加密凭据与元数据 | 清理成功 |
| yearning_it_6b0b803d6c1e203ac921f98b | 扩展后的完整套件 | 清理成功；临时用户删除成功 |
| yearning_it_6b0b84712ec08ffdd7c906b9 | 修复后完整套件，包含int64类型恢复 | 全部通过，清理成功；临时用户删除成功 |

## 执行结果

| 验证 | 结果及实际断言 |
| --- | --- |
| 加密口令连接与元数据 | 通过：主服务解密后连接、库/集合发现、字段取样、系统库过滤及排除库配置 |
| insert/update/delete 与恢复候选 | 通过：实际数量、写后查询及逐条重新进入 Engine.Exec 回放，简单整数与字符串数据一致 |
| update 无变化及无匹配 | 通过：无变化返回匹配数2、无候选；无匹配返回已知0 |
| 重复键批量插入 | 通过：已插入1条后出现重复键，状态 partial、已知影响1、无恢复候选；查询确认实际仅1条 |
| 规则影响数 | 通过：限额2，匹配3条在写入前拒绝且零修改；匹配2条允许执行，确认实际2条 |
| 快照文档上限 | 通过：1000条允许并返回1000；1001条拒绝且零修改 |
| 快照字节上限 | 通过：两个各含9 MiB字符串的文档，累计超过16 MiB时拒绝更新，查询确认零修改 |
| 索引 DDL 与最新规则复检 | 通过：createIndexes/dropIndexes成功且无恢复候选；禁止drop规则生效并保留集合；允许后在测试库执行drop成功 |
| 库内临时用户权限 | 通过：createUser、grantRolesToUser、revokeRolesFromUser、dropUser；角色范围均为测试库，cleanup再次核对删除 |
| 恢复 BSON int64 类型 | **失败**：原字段long为int64(42)，修改另一个字段后执行恢复候选，long变为int32(42) |

首次审查的命令及退出结果（修复前）：

- 仓库根目录：go test ./src/model -run '^TestMongoLiveMetadata$' -v -count=1 —— 真实元数据测试通过。
- engine/：go test ./internal/server -run '^TestMongoLiveIntegration$' -v -count=1 —— **退出1**；6个直接子用例通过，RecoveryPreservesBSONInt64失败，限额用例中的2个子用例通过。已在退出前成功清理测试库。
- 仓库根目录与 engine/：go test ./... —— 常规测试通过；未配置真实地址时显式跳过真实测试，不能覆盖或抵销上面的真实失败。
- 本轮没有修改前端代码，未重复运行已通过的74项前端测试与生产构建。

## Standards：规范与集成审查

### S1 [P2] 活动工单恢复候选未通过读取接口返回

位置：src/handler/fetch/fetch.go:382。新的执行保存路径在 src/handler/order/audit/impl.go:394 将候选写入 CoreRollback.RecoveryPlan，SQL为空。但 FetchOrderDetailRollSQL 仍只 Select(sql)。因此活动工单详情调用 /fetch/roll 时始终拿不到 recovery_plan，新增展示无法工作；归档详情读取全列，不受此处影响。

证据：字段选择、写入位置与 front/src/components/orderProfile/results.vue:158 的读取链路一致可追踪；前端测试直接mock包含recovery_plan的响应，掩盖接口缺字段。属于集成正确性缺陷，未发现需要单独报告的编码风格硬违规。

建议：读取SQL及recovery_plan并保持id顺序，补真实处理器返回plan-only记录的契约回归。

## Spec：方案符合度审查

### C1 [P2] Redis COPY 源键类型未在写入前校验

位置：engine/internal/rediscmd/exec.go:78–81。方案5.2要求“stream、模块类型及语义未验证的键元数据先拒绝写入”。COPY只为目标键采集前镜像；源键虽然在WATCH中，但没有类型检查。stream源键与不存在目标键的COPY因此会先写入新stream，再在后镜像拒绝不支持类型，返回partial。这个行为违反写入前拒绝的要求；不属于已注明的Lua服务端资源限制。

证据：TestExecuteUsesSharedKeySemantics明确断言COPY只读取destination；snapshot脚本在后镜像才对新目标的stream类型报错。此项为代码追踪结论，未连接真实Redis复现。

建议：在WATCH保护内校验COPY源键类型及未支持元数据，同时继续只为真正写入目标保存恢复快照。

### C2 [P2] Redis 检测预计影响键数在主服务转换中丢失

位置：src/engine/convert.go:177–194；引擎赋值位置：engine/internal/server/check_redis.go:32–34。方案5.1要求“检测值为去重后的可能写入键数”，公共契约要求数量、单位和确定性。Check(MSET a 1 b 2)设置Affected=2、AffectUnit=key；RecordFromAPI和本地engine.Record仍只有旧AffectRows，FetchSQLTest转换后返回affect_rows=0，没有新计数与单位。

证据：引擎Check赋值 → FetchSQLTest的RecordFromAPI → 本地Record的JSON字段，三处代码可直接核对。此项为接口转换链路审查，未用真实Redis验证。

建议：将新计数与估算语义传到检测响应和消费端，避免把预计键数展示为真实影响数，并保持MySQL旧字段兼容。

## 真实测试补充发现

### L1 [P2] 恢复候选丢失 BSON int64 类型

位置：engine/mongodb/exec.go:621–623。mustJSON以relaxed模式MarshalExtJSON，int64(42)输出普通42，ParseCommand再解码时得到int32。恢复使用整文档替换，所以即使原更新仅改v，也会改变未修改long字段的BSON类型；delete的重插入候选使用同一序列化方法，同样受影响。人工审核与重新审批不修复序列化丢失的类型。

真实复现：engine/internal/server/mongo_live_test.go:173。驱动先写入int64字段；通过Engine.Exec更新另一字段；解析并重新提交生成的候选；读取原始BSON比较类型。两轮均得到got=32-bit integer，want=64-bit integer。这是迁移到共享包时沿用的旧序列化缺陷，本轮真实验收补充发现，并非新增加的序列化算法。

建议：恢复候选使用保留BSON类型的canonical Extended JSON，并覆盖小int64、数值_id、日期、Decimal128、二进制和嵌入文档的恢复验证。

## 范围与结论

首次审查记录4项P2：Standards 1项、Spec 2项、真实测试补充1项；未确认新增P0/P1问题。首次报告时4项尚未修复，用户随后授权修复并已通过回归，详见顶部最新状态与修复报告。新增测试、操作说明与报告留在工作区，未提交、推送或重启服务。

真实测试验证了引擎执行和主服务模型路径；未对运行中的Yearning审批页面/API做端到端写入、未改真实元数据库或验证迁移/归档、未做并发写入/断网/选主故障注入、未运行race或负载测试。MongoDB snapshot/write仍非事务，顺序测试不能证明并发影响数严格上限或恢复隔离。首次审查时未执行的本地Redis真实Lua验证现已完成，云代理兼容认证仍未执行。
