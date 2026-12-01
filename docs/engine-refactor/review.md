# 多引擎重构审查记录

> 状态：历史设计 / 阶段记录。当前行为与后续证据见[专题索引](README.md)；本文中的待办、进程和部署状态保留当时语义。

日期：2026-11-28。分支：feat/redis-rules。基线：e322a214177ec494b173a225df5e8914ebf6915d。

## 审查范围与方式

对照已批准方案检查公共目录与调度、连接和规则契约、MongoDB/Redis 共享语义、执行状态与影响数、写入重试保护、恢复候选、查询预算及前端展示。各模块完成后交叉检查关键路径；主线程复核集成与故障测试。测试替身和 RESP 协议夹具不能证明真实数据库行为。

## 发现与处理

| 严重度 | 发现 | 处理与验证 |
| --- | --- | --- |
| P1 | Redis 先接收完整集合或 DUMP 再检查字节预算，客户端可能先分配巨大响应 | 类型、元素数、逐值和 DUMP 字节检查移到服务端 Lua 返回内容之前；前、后镜像共用预算。协议测试覆盖超限及写后失败；真实 Lua 验证另列。 |
| P1 | 通用 Redis proxy 的 WATCH/MULTI/EXEC 语义没有验证 | 在连接前拒绝 proxy 写工单；连接、元数据与只读查询保留。拒绝路径有测试。 |
| P1 | 写入网络错误、结果保存失败或缺少结果时可能被重放 | 非 MySQL 派发前提交 unknown 保护记录，保存规则版本与快照；仅所有明细和整次尝试均为 not_started 才允许再次派发。覆盖未知、部分成功及落库失败。 |
| P1 | MongoDB 索引 DDL 候选可能删除已有索引或错误恢复定义 | createIndexes / dropIndexes 均不输出恢复候选，明确索引差异需人工核对。 |
| P1 | MongoDB update 未确认 nModified 也可能生成恢复候选 | 缺失或无效修改数按结果不确定处理，不输出恢复候选；零修改不输出候选。 |
| P1 | MongoDB 重复 _id 可能在去重后漏计快照数量和字节 | 每个文档先完整记账；不能唯一识别目标时在写入前拒绝。 |
| P2 | MongoDB 多文档 update 候选不符合单子句执行约束 | 候选拆为独立单子句命令；仍需重新审核，不能直接自动回放。 |
| P2 | MongoDB 非确定性 filter 在快照和写入时可能选择不同文档 | 拒绝已知随机及操作时间相关选择形式；这不提供并发隔离。 |
| P2 | 管理入口与引擎入口对 connection 的 JSON 校验不同 | 共享 ConnectionConfig.UnmarshalJSON 拒绝命名空间内未知、重复、大小写变体字段；Validate 检查类型和互斥配置。 |
| P2 | 未知规则字段、级别与负限额可能静默生效 | 共享规则解码器校验精确命名、重复字段、error/warn/observe、非负数；管理保存/历史恢复及 Check/Exec 一致检查。 |
| P2 | Redis Cluster 元数据只访问单节点，错误或截断不明确 | 覆盖全部主节点，至少一页，去重并限定调用/字节/数量预算；错误向上传递，返回来源、截断和覆盖信息。 |
| P1 | 启动升级未迁移归档表，按物理列位置复制可能因新增字段失败或错配 | 全部归档模型加入安装和升级共用迁移清单，工单与查询归档改用显式列名；离线迁移列表和实际 SQL 测试通过。 |
| P2 | 申请页检测遗漏当前连接契约，且读取数据源失败后仍可能派发 | 补齐 SourceID 与 Connection；数据源缺失或读取失败立即返回，使用已保存配置且拒绝请求覆盖。认证路由至引擎的 fetch 测试通过。 |
| P1 | 非 MySQL 自动任务可能绕过执行保护直接派发 | 自动任务统一调用 ExecuteWorkOrderWithLimit，沿用 guard、结果落库及禁止未知结果重放；SQL 引擎保留自动任务影响数限制。personal/audit 故障及 MySQL 兼容测试通过。 |
| P2 | 数据源列表与搜索仍使用旧 IP，新连接地址不可见 | 前后端均按匹配的命名空间读取地址，SQL 使用原 IP；分页与计数共用绑定参数过滤。Go 与前端测试通过。 |
| P2 | 编辑来源于安全列表时可能清空 TLS，空密码连接测试未复用已保存凭据 | TLS 缺省保留、显式空字符串清除、null 拒绝；管理员连接测试在服务端读取并解密已保存密码，保留本次填写的连接地址，返回错误前脱敏。管理接口及表单测试通过。 |
| P2 | Windows 架构测试根目录上溯不能正确终止 | 使用 filepath.Dir 判断父路径；Windows 定向及全量测试通过。 |

## 需保留的边界

- MongoDB 快照与写入是独立操作；不提供并发条件下的严格影响数上限，也不保证补偿不会覆盖并发变更。预检查通过不能当作事务保证。
- Redis 预算限制返回客户端的快照内容，Lua 的 SCAN 和 DUMP 仍会在 Redis 服务端分配内存和占用时间。没有硬服务端内存或运行时间上限。
- Redis 写入要求 Redis 7+；原生 cluster 仅支持所有读取键和写入键同槽。proxy 写入明确拒绝。
- 恢复仅为 manual_review 候选。source_fingerprint 是配置身份提示，requires_manual_approval 是要求；没有自动恢复审批、授权或执行 API。24小时仅供人工审核参考。
- 独立 ValidateRecovery 后再执行候选存在竞争窗口，不能视为原子恢复。
- 元数据为有预算的抽样；查询字节检查不能证明驱动接收或分配的硬内存上限。
- 2026-11-28离线审查时未运行真实数据库。2026-11-29已完成追加真实MongoDB和本地Redis验证；未做race、负载及云服务兼容认证。可复验入口见 final_report.md。

## 结论

交付范围为公共接入、MongoDB 完善及 Redis 重构主链路，并保留上述限制。原方案中的自动恢复审批执行、实例能力探测与真实环境认证不属于本轮已验收能力。最终测试结果和发布要求以 final_report.md 为准。

## 2026-11-29 追加真实验收与审查

首次追加审查连接真实MongoDB，扩展恢复类型测试失败并记录4项P2，详见 [真实 MongoDB 验证与审查](mongodb-live-review-2026-11-29.md)。用户随后授权修复，4项均已修复，真实MongoDB完整回归通过。本地Redis7.4验证又复现并修复hash字段过期未拦截，五类型、预算、TTL、候选恢复及引擎完整链路通过，见 [审查修复与真实Redis验证](redis-live-fixes-2026-11-29.md)。最新结果优先于本文件2026-11-28的离线验收结论。

修复复核：主线程按方案核对四项修复、MySQL兼容及真实结果，独立只读审查再次核对生产调用链、BSON序列化、WATCH源键与目标快照、HFE拦截和回归测试，未发现新增阻塞问题或可复现未解决缺陷。Redis7.0缺少字段过期命令的分支仅做静态核对，本轮真实版本为7.4.0。临时实例已确认DB0/DB2无残留键、进程退出、端口关闭，下载包及运行目录删除。


## 2026-11-30 单一契约与公共接入复核

本轮复核对象：提交 `fe1434a`（159 文件，+2899 / -2062），覆盖 engine/、src/、front/src 与文档。复核以独立执行的测试与浏览器验证为准，不采信实现方自报。

### Critical（已修）

| 问题 | 处置 |
| --- | --- |
| `src/handler/fetch/fetch.go` 的库/表列表仍走 `s.DBType != 0` 分支 + MySQL 内联 `SHOW DATABASES` / `SHOW TABLES`，五种引擎存在两条元数据路径 | 改为统一 `dbengine.For(s.DBType).ListDatabases/ListCollections`；`sqlEngine` 已实现等价语义（系统库剔除 + `ExcludeDbList` + `SHOW TABLES FROM`） |
| `api.ValidateRules(kind, nil)` 返回 nil，空规则集静默放行 | 改为 fail-closed：nil 规则集返回「规则集为空，拒绝派发」，Check 与 Exec 走同一函数 |
| 引擎 `normalizeKind` 把空 kind 隐式映射为 mysql，未配置类型的数据源按 MySQL 审核 | 删除兜底，空 kind 明确拒绝并提示显式配置 |

### Major（已修）

| 问题 | 处置 |
| --- | --- |
| `engine/internal/server/exec.go` 的 `h.kind != "mysql"` 分支使 MySQL 拿不到 `ExecutionState` / `AffectedKnown` / `AffectUnit`，三种 SQL 引擎结果语义不一致 | 去掉特例，mysql / postgres / doris 统一填充执行结果语义与逐条 Record 同名字段 |
| `RecoveryPlan.Version` 与 MongoDB 内联恢复计划的 `json:"version"` 残留，恢复候选仍带版本号且 `parseRecovery` 以版本号判真伪 | 删除字段与校验，改为校验必需字段（Kind / Mode / DB / Keys 与 Pre 一致 / RequiresManualApproval / 数量上限），并显式拒绝仍带 `version` 键的旧候选 |
| 前端存在 5 处 MySQL 专用分支（`dbTypeDialect` 的 `default→'mysql'`、`DBType` 数字常量、`dbForm` 写死 `db_type:0/port:3306`、未知引擎 Redis 端口兜底、`execution.ts` 的 `dbType===2||===3`） | 全部改为按 `/fetch/engines` 目录描述符渲染；目录缺项时拒绝创建/保存并提示未知引擎 |

### Minor

| 问题 | 处置 |
| --- | --- |
| `front/src/views/manager/rules/rules.vue:240` 的 `vue/no-dupe-keys`（`engine` prop 与 `engine` ref 同名） | 既存问题，非本轮引入，未擅自扩大改动 |
| 申请/查询链路的 SQL 回滚入口仍按数字 `db_type` 分支 | 本轮范围外，建议后续改走目录 kind；注意 `results.vue` 改走目录时需在目录加载失败时保留回滚入口，否则会丢功能 |

### 保留项复核（确认未误删）

- `CoreSqlRecord.RuleVersion`：工单执行记录的规则快照标记，非数据源版本，保留。
- 历史工单记录 `execution_state` 等新列为空时回退 `state` / `affect_row`：空值防御，不是旧版本兼容层，保留。
- `/api/v2` 接口路径前缀、应用版本字符串、AGPL 文案、GORM `SkipInitializeWithVersion`、bytebase 生成代码：均非数据源契约版本，保留。

### 独立验证证据

- `cd engine && go test ./... -count=1`：14 个有测试的包全部 ok（含 `api` / `ruleset` / `internal/server` / `mongocheck` / `redischeck` / `rediscmd` / `mongo` / `mongodb` / `rediscommand` / `redisconn` / `mongoconn` / `dorischeck` / `archguard` / `customrules`）。
- 仓库根 `go test ./...`：全绿；`go build ./...`：通过。
- 前端 `pnpm test`：15 个文件 / 101 项全通过；`pnpm exec vue-tsc --noEmit`：exit 0；`vite build`：成功。
- 浏览器：规则页 MongoDB / Redis 页签名称下方分别显示 `mongo.*` 与 `redis_*` 稳定契约键标签；工单项目行动作显示「展开 / 收起」，与同行「详情」按钮同宽，状态与行展开同步；数据源表单按引擎目录渲染，目录缺项时禁用保存。
