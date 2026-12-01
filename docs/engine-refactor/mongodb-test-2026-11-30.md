# MongoDB 测试记录（2026-11-30）

> 状态：验收记录（仅适用于本次代码与环境）。当前行为与后续证据见[专题索引](README.md)；本文中的待办、进程和部署状态保留当时语义。

状态：**真实数据源回归通过**。测试连接真实 MongoDB 8.3.7、包含两个成员的副本集，运行当前工作区源码。未重启现有服务，未部署新二进制。

## 结果

以下计数包含父测试与子用例，不表示独立场景数量。

| 范围 | 通过 | 失败 | 跳过 | 通过的包 |
| --- | ---: | ---: | ---: | ---: |
| 引擎 | 391 | 0 | 2 | 6 |
| 应用 | 391 | 0 | 2 | 6 |
| 合计 | **782** | **0** | **4** | **12** |

其中真实 MongoDB 测试及子用例共 **25 项**（引擎 16 项、应用 9 项）。五个真实测试入口全部执行通过：`TestMongoLiveIntegration`、`TestExecuteRollbackIntegration`、`TestMongoLiveMetadata`、`TestMongoLiveMetadataAdapter`、`TestMongoCommandIntegration`。

四项跳过均为其他外部服务测试：`TestRedisLiveIntegration`、`TestRollbackBuilder`（MySQL）、`TestRunMasksEveryType`（MySQL）、`TestRedisQueryIntegration`。

此前存在的握手 EOF / `ReplicaSetNoPrimary` 问题在用户要求重试后消失，本轮已完成认证、读写及清理。用户已明确授权复用此前测试会话的凭据；凭据仅通过进程环境传递，未写入源码或报告，日志输出经过口令与完整连接 URI 脱敏。

## 执行命令与证据

在 `engine/` 下执行：

```powershell
go test -json -count=1 -timeout=12m ./internal/server ./internal/mongocheck ./mongo ./mongodb ./mongoconn ./mongoguard ./ruleset
```

在仓库根目录执行：

```powershell
go test -json -count=1 -timeout=8m ./src/model ./src/lib/dbengine ./src/handler/personal ./src/handler/manage/db ./src/handler/fetch ./src/handler/order/...
```

授权运行器注入真实连接配置并显式开启隔离写入、临时用户测试；旧执行层测试也注入真实 URI 和随机测试库。运行器在测试前探测服务器版本和副本集信息，在结束后清理公共测试库并核对其已不存在。

原始证据保存在本地忽略目录：

- `.tmpgotest/mongo-current/live-run.log`：真实版本、套件通过状态、公共测试库清理验证。
- `.tmpgotest/mongo-current/engine-live.json`：最终引擎测试事件及独立测试库清理记录。
- `.tmpgotest/mongo-current/application-live.json`：最终应用测试事件及独立测试库清理记录。
- `.tmpgotest/mongo-current/application-live-before-fix.json`：首次真实测试发现的重复字段错误。
- `.tmpgotest/mongo-current/engine-live-first-pass.json`：首轮引擎通过记录。
- `.tmpgotest/mongo-current/connection-diagnostic.log`：此前的连接诊断，已不构成本轮阻塞。

## 实际覆盖

| 入口 | 已验证范围 |
| --- | --- |
| `engine/internal/server/mongo_live_test.go` | 真实版本探测；隔离库 CRUD 与影响条数；无变化/无匹配；重复键部分写入；影响数规则限额；1000/1001 文档快照边界；16 MiB 快照预算；update/delete 恢复时保持 BSON int64、ObjectID、Date、Decimal128、Binary、嵌套文档及数组的值与类型；索引 DDL；缺失/不完整 DBA 特批被阻断及明确特批执行；库内临时用户权限 |
| 同上：HTTP 引擎入口 | 缺失令牌返回 401 且无写入；`mongo.multi_write` 稳定规则 ID；error/warn/observe 级别返回、阻断或执行行为；真实写入后的数据和影响条数 |
| `engine/mongodb/command_test.go` | 驱动执行层 insert/update/delete 与恢复后数据核对；随机集合隔离；独立超时清理，先清理集合再断开客户端 |
| `src/model/mongo_live_test.go` | 加密凭据连接；数据库与集合发现；字段采样；系统库与排除库过滤 |
| `src/lib/dbengine/mongo_live_test.go` | 适配层连接；异构字段类型合并；空集合返回非 nil 空字段；主键与复合唯一索引字段顺序；查询树类型；Advisor 字段采样 |
| `src/handler/personal/mongo_test.go` | find/aggregate 条数预算；更小的用户 limit；大小写不敏感字段脱敏；字段顺序；count/distinct/listCollections/listIndexes；阻断 update/delete/$out/$merge 并查询确认无副作用；检查真实发送命令的超时字段 |

恢复候选测试已按当前接口核对 `mode=manual_review`、目标库及非空命令；危险操作的测试特批仅作用于独立测试库。

## 真实测试发现并修复的问题

首次应用真实测试返回：

```text
(IDLDuplicateField) BSON field 'listCollections.maxTimeMS' is a duplicate field
```

当前 MongoDB Go 驱动 v2.9.3 会根据 context 截止时间生成 `maxTimeMS`，查询入口同时显式添加该字段，导致实际 BSON 请求重复。已修复 `src/handler/personal/mongo.go`：保留最多 60 秒的查询预算，把更小的有效用户 `maxTimeMS` 转为 context 截止时间，调用 `RunCommand` 前移除显式字段，由驱动生成一次。

真实命令事件监视器验证 find、aggregate、listCollections、listIndexes、count、distinct 均只发送一个 `maxTimeMS`；带 `maxTimeMS:5000` 的 find 实际预算大于 0 且不超过 5000 毫秒。原失败入口和最终完整回归均通过。

## 隔离与清理

本轮只在随机命名空间写入测试数据及创建临时用户，以下测试库均已清理：

- `yearning_it_6b0cda72d9d4c1c20a0191c1`：公共执行与查询测试库；删除后通过列库确认已不存在。
- `yearning_it_6b0cda78ce96d58ec3124b26`：引擎 CRUD、HTTP、DDL、权限测试；清理已记录，临时用户清理通过。
- `yearning_it_6b0cda9168fd42af2598dc93`：模型元数据测试；清理已记录。
- `yearning_it_6b0cda920a0a2fc09d91491d`：适配层元数据测试；清理已记录。

首次失败和中间回归的隔离库也已清理，相关记录保留在本地测试日志中。

## 验证边界

本轮覆盖当前源码的真实数据库访问和引擎 HTTP 规则执行，未覆盖浏览器经主服务 HTTP/WebSocket 的完整工单审批生命周期。TLS/SRV、故障切换、网络中断时的未知执行结果、并发写入与恢复冲突未演练。顺序恢复测试不证明原子回滚或并发隔离保证。
