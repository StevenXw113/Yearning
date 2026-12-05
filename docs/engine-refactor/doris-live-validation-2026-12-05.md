# Doris 真实数据源验收记录

日期：2026-12-05，Asia/Shanghai。

本轮真实实例验收 **126 项检查通过、0 项失败**，覆盖公共接口、审核、查询、审批、真实写入、执行失败和清理。另行运行的代码回归仍有失败，不能将本结果描述为“所有测试全绿”或生产可靠性认证。

## 环境与证据

| 项目 | 实际环境 |
| --- | --- |
| 真实服务器 | `146.56.205.86` |
| Doris | FE/BE 均报告 `doris-2.1.11-rc01-97b77e6cda`，单 FE、单 BE |
| 访问链路 | 本地平台 → 公共引擎接口 → SSH 隧道 → 远端真实 Doris |
| 本地平台 | `127.0.0.1:8000`；引擎 `127.0.0.1:13307` |
| 数据库 | `yearning_doris_dev` |
| 平台数据源 | 变更 `3u4u`、查询 `3Jdm`；独立变更、只读账号 |
| 测试隔离 | 只操作 `yr_live_20261205_` 前缀的临时表；元数据库仅只读查询工单状态 |
| 规则 | 沿用 `Doris development baseline`；未更改保存的源、规则和审批流程 |

- [真实验收逐项证据](evidence/doris-live-validation-2026-12-05.json)：每项断言、接口返回、真实查询结果、工单编号和最终清理结果，凭据已脱敏。
- [代码回归结果](evidence/doris-regression-validation-2026-12-05.json)：包结果、失败测试名称与输出、跳过项；与真实验收分别计数。

126 是本轮验收断言数，包含成功、预期拒绝、状态及清理检查，不是压测请求数。真实验收无跳过。

## 实际覆盖

| 范围 | 已验证结果 |
| --- | --- |
| 基础设施 | FE/BE Alive、实际版本、会话 SQL mode、平台与引擎健康 |
| 公共数据源接口 | 两个数据源连接探活、错误密码拒绝、库/表/字段、查询树 |
| 建表 | 正式工单创建 Duplicate、Unique Merge-on-Write、Aggregate 三种模型，1 桶、1 副本 |
| 数据语义 | Unique 同键覆盖；Duplicate 保留重复行；Aggregate 重复 SUM 累加；中文、分号、NULL |
| 原生审核正向 | SELECT、INSERT、UPDATE、DELETE、CREATE、INSERT SELECT、CTE、多语句、注释与字符串内分号 |
| 规则 | 分布方式、桶数、副本数、KEY 提示、无 WHERE 与恒真条件、部分列写入限制、级别覆盖 |
| 不支持及危险语法 | ALTER、CTAS、LIKE、外部引擎、AUTO 桶、SET/USE/BEGIN、LOAD/EXPORT/OUTFILE、hint、未知及外部函数、SLEEP、变量、占位符、OVERWRITE、畸形 SQL、未闭合与可执行注释均拒绝 |
| 审核副作用 | 公共审核接口返回 DBA 要求，未执行待审 INSERT |
| DBA 与工作流 | pending 拦执行、理由必填、批准后执行、拒绝后禁止写入、重复批准拒绝；特批不能绕过 TRUNCATE 禁令 |
| 执行方式 | 人工执行、末级审批立即执行、分钟级定时执行，真实数据均可见；定时工单由 DelayScheduler 执行并留痕 |
| 执行幂等保护 | 已完成工单重复执行拒绝；同工单 3 个并发请求只有一个执行成功，Duplicate 表只新增一行 |
| 真实查询链路 | 使用查询页同一 WebSocket 协议，验证 SELECT、NULL、中文、CTE、JOIN、聚合、多结果集、空结果及审核 warning 继续返回数据 |
| 查询防写 | INSERT/UPDATE/DELETE/DROP、混合读写、OUTFILE、SET、hint、未知函数均拦截；非法 schema/token 拒绝；数据未改变 |
| 数据库最小权限 | 只读账号直接向测试表 INSERT，被 Doris 拒绝 |
| 查询结果上限 | 写入 1005 行后，查询页实际返回 1000 行 |
| 错误与状态 | 错误连接审核拒绝，执行为 not_started；运行时错误保留已提交结果、停止后续语句、禁止危险重试与跳过 |
| 恢复与清理 | 未伪造反向回滚 SQL；通过 3 张 DROP 工单删除全部临时表；最终 FE/BE、平台与引擎正常 |

## 执行语义的实际结论

1. 批量工单 13 的第一条 INSERT 已提交；第二条向 NOT NULL 键写 NULL，被实例拒绝并报告通用错误；第三条未开始。平台保存的逐句状态依次为 `succeeded / unknown / not_started`，工单为失败。第一条数据确实存在，第三条数据不存在。通用错误不能证明未提交，因此保守记录 unknown，并拒绝 retry、skip。
2. 临时请求设置 `max_affect_rows=1` 后，一条写入两行的 INSERT **先提交两行，再中止后续语句**，返回 partial。该规则不是提交前的行数硬限制，已提交语句不会自动回滚。此请求未修改保存的规则集。
3. UPDATE、DELETE 实际生效，但驱动不能提供可靠的影响行数；结果以 `affected_known=false` 表示，未把未知数量显示成确定的 0 行。
4. INSERT 成功记录包含 `SHOW LAST INSERT` 的事务可见证据，并通过独立查询核对数据。查询审核中的扫描字节、内存、耗时仍为 UNKNOWN/WARN；1000 行结果上限不能证明远端扫描成本受控。

## 代码回归：尚未通过

执行命令见结构化回归证据。引擎完整回归有 **19 个包通过、1 个包失败**，另有 2 个包无测试；21 项测试因缺少相应集成环境等原因跳过，不计作本轮 Doris 真实测试通过。

失败的引擎顶层测试：

| 测试 | 本轮观察 |
| --- | --- |
| `TestCheckDorisMultiCreateOneRecordEach` | 测试不提供真实连接，当前入口先拒绝无效连接，因此未返回旧期望的两条审核记录 |
| `TestCheckDorisCreateWithoutDistribution` | 测试假设无连接即可审核建表，当前入口要求真实会话 |
| `TestSplitDorisStatements` | 旧期望删除注释、容忍未闭合注释；当前切分保留注释并拒绝未闭合注释 |
| `TestQueryRejectsWriteStatement` | Doris 测试未传匹配数据源，当前先返回源缺失错误；旧期望是 level=1 语句记录 |

主程序 `src/lib/dbengine`、`src/lib/calls`、`src/engine`、`src/handler/fetch` 全包通过。`src/handler/order/audit` 与 `src/handler/personal` 未通过，另有 10 项集成测试跳过。失败顶层测试：

- `TestCrossEngineDBAExecutionGates`
- `TestExecuteWorkOrderForwardsSourceID`
- `TestExecuteWorkOrderForwardsTypedConnection`
- `TestExecuteWorkOrderLegacySQLReplyIsUnknown`
- `TestExecuteWorkOrderReusesGuardAsFirstRecord`
- `TestAutoTaskGuardedExecution`

前五项涉及旧测试数据缺少有效 PostgreSQL/Doris 地址或 MongoDB/Redis 类型化连接，新的公共连接校验在派发之前拒绝。自动任务用例出现“engine was not called”，测试数据包含占位 SQL、缺失连接配置，且现有 Doris DML 必须走 DBA 审批，不能用自动任务绕过。**本轮未修改这些测试或放宽运行时校验；这些失败仍需修复测试数据与断言并重新回归。** 真实人工、审批即执行和定时执行已分别验证通过，不据此宣称整个自动任务套件通过。

## 清理及保留记录

- 建立并保留平台测试工单 **1–18**，包括成功、DBA 拒绝、运行结果未知和清理工单；记录作为本轮审计证据。
- 清理工单 **16–18** 已成功执行，三个临时测试表均不存在。
- `SHOW TABLES` 最终只剩原有 `connection_checks`，其行数仍为 0。
- 平台原有 **7 个数据源**保留；最终平台、引擎健康，FE/BE 均 Alive。
- 本轮未修改产品代码或重新部署版本。

## 验收边界

这是单节点真实功能验收。未覆盖多 FE/BE 高可用、节点故障切换、真实网络中断后的事务恢复、备份恢复、长时间或大数据量压测、TLS、多租户撤权/脱敏全矩阵及所有 Doris 版本与 SQL mode。未覆盖的流式导入、外部 Catalog、异步物化视图和本引擎明确拒绝的 SQL 不在支持范围内。本轮也未进行浏览器点击层面的视觉验收；查询功能验证使用真实查询页协议。
