# 多引擎重构实施报告

> 状态：历史设计 / 阶段记录。当前行为与后续证据见[专题索引](README.md)；本文中的待办、进程和部署状态保留当时语义。

日期：2026-11-28。分支：feat/redis-rules。起始提交：e322a214177ec494b173a225df5e8914ebf6915d。

## 实施结果

按公共接入、MongoDB 完善、Redis 重构顺序实现。仅 MySQL 保持旧字段、空 kind 映射、规则顶层、执行明细及回滚路径兼容；MongoDB/Redis 直接采用当前唯一契约，不做旧开发配置的双读或自动转换。

### 公共引擎接入

- engine/api/engines.go 统一描述 kind、DBType、连接和规则契约、语言、资源、能力、影响单位与恢复方式；描述是已实现能力，不代表已探测某个实例的权限或版本。
- engine/internal/server/registry.go 注册 Check/Exec/可选 Query 处理器；未知类型显式拒绝。主服务类型映射与 dbengine 复用同一目录。
- /api/v2/fetch/engines 通过现有用户认证返回目录，engine 的 /v1/engines 使用引擎认证；前端新增、编辑和连接测试据目录展示字段及能力。
- MongoDB/Redis connection 与规则命名空间使用统一契约；拒绝未知或重复的内部字段、错误大小写、混合配置、非法级别及负限额。密码通过现有专用字段加密存储、调用前解密，地址不能携带凭据；TLS PEM 使用独立字段。
- 数据源列表展示及搜索使用新连接地址。编辑时空密码保留原密码；管理员连接测试可在服务端复用已保存密码。TLS 字段缺省保留、显式空字符串清除，安全列表不下发 TLS 材料。检测入口传递已保存的当前配置，数据源读取失败时停止派发。

### MongoDB

- 主服务与引擎共用 engine/mongoconn：seed、URI/SRV、认证库、TLS PEM、上下文取消、连接与清理超时；关闭自动写重试。移除重复连接及解析实现。
- engine/mongodb 为共享命令入口，审核、提交、查询与执行使用一致的分类和校验；执行前再次按请求规则复检，查询审核失败则拒绝取数。
- 保留服务端已报告的影响数（update 展示 n 匹配数，不等同 nModified），区分成功、部分执行与结果未知；写错误、write concern 错误、响应缺失或快照不完整时不输出误导性恢复候选。
- 快照最多1000个文档、累计BSON 16 MiB；插入预算及快照失败在写入前拒绝。重复目标、随机选择、非确定性单条选择和不支持的语法提前拒绝。
- 查询限制首批/行数、maxTimeMS及接受字节，主动关闭遗留cursor。字节检查不是驱动分配硬上限。
- createIndexes / dropIndexes 均不生成恢复候选，索引定义与现场差异需人工核对；更新须确认修改数才考虑候选，补偿命令拆成单子句且不使用 upsert。

### Redis

- engine/rediscommand 作为唯一命令语义来源，提供源键、目标键、受影响键及完整参数校验；严格要求 dbN，拒绝非法 schema 和管理子命令绕过。
- engine/redisconn 共用 standalone/cluster/proxy 连接配置、认证、TLS和取消处理；模式必须显式配置。proxy保留连接和只读操作，写入明确拒绝。
- 写入前复检规则及实际DB范围；使用WATCH、前镜像、一次MULTI/EXEC写入和原子后镜像，不自动重试。冲突和EXECABORT为not_started，确认写后镜像失败为partial，确认丢失为unknown。
- 影响数按数据或绝对过期时间实际变化的键统计，单独返回数量是否已知。快照默认最多1000键、每键10000元素、单值/序列化值1 MiB、总16 MiB；配置只能收紧。Lua先检查预算再向客户端返回内容。
- 使用Redis7+ PEXPIRETIME保存绝对过期时间；原生cluster仅支持所有相关键同槽。支持二进制值，恢复JSON拒绝非UTF-8键。
- 查询在连接前校验有界读取、请求字节和目标库，响应检查行数、字节及展示大小；保留SCAN游标并提示后续页，超限不静默丢弃游标或裁剪。
- 元数据覆盖所有cluster主节点、去重，限制100次SCAN、200键和1 MiB；返回来源、截断及节点覆盖信息，任何节点错误向上传递。

### 执行记录和恢复

非MySQL派发前先持久化unknown保护记录及实际规则快照。自动任务同样经过统一执行保护，SQL 引擎保留自动任务影响数限制，MySQL 继续使用原执行路径。明细持久化失败不允许再次自动派发；只有每条明细和整次尝试都明确not_started才允许重试。uint64影响数、确定性、单位、状态与恢复候选贯通主服务、工单详情及归档展示。安装与启动升级共用归档模型迁移清单；归档复制显式列名，避免新增字段在旧表中的物理位置不同导致错配。

恢复候选绑定数据源ID、配置指纹、数据库、工单、生成时间与24小时参考期限，要求人工审核。未提供自动恢复审批或执行API。Redis PlanCommands只生成候选，ValidateRecovery只做只读检查，二者之间不构成原子恢复。MongoDB快照与写入不在事务内，也不提供并发条件下的硬影响数上限。

## 验证

2026-11-28 离线验证结果：

| 工作目录 | 命令 | 结果 |
| --- | --- | --- |
| 仓库根目录 | `go test ./...` | 通过，包含自动任务、数据源编辑/搜索、检测入口和归档升级回归 |
| `engine/` | `go test ./...` | 通过，包含连接 JSON、规则边界、MongoDB 结果、Redis 协议与预算测试 |
| `front/` | `pnpm test` | 11个文件、74项测试通过 |
| `front/` | `pnpm run build` | TypeScript 检查与生产构建通过 |
| 仓库根目录 | `git diff --check`（允许仓库 CRLF） | 通过 |
| `engine/` | Redis 集成地址与 Lua 定向测试 | 集成地址校验通过；真实 Lua 测试因未设置 YEARNING_REDIS_TEST_ADDR 跳过 |

前端构建包含现有 Vite 配置加载、OrderProfile 组件重名及大 chunk 提示。前端测试中 happy-dom 输出禁用恶意 iframe 加载的 DOMException，测试通过。未运行 race：验证使用非 cgo 环境。

2026-11-28的实施验证没有连接真实数据库。2026-11-29追加真实MongoDB8.3.7验证发现int64恢复类型变化等4项P2；用户授权后已全部修复，完整真实Mongo回归通过。首次问题与失败保留在 [MongoDB审查记录](mongodb-live-review-2026-11-29.md)。随后临时运行仅绑定loopback的redis-windows7.4.0，五类型、影响键数、默认及收紧快照预算、TTL、候选RESTORE、DB选择、规则与完整引擎调用均通过，且修复真实发现的hash字段过期未拦截。最新证据见 [修复与真实Redis报告](redis-live-fixes-2026-11-29.md)。

修复后，根目录及engine的全量Go测试通过；engine全量运行启用真实Redis入口。前端12个文件82项测试、vue-tsc与生产构建通过。/fetch/roll现可返回plan-only记录；Redis检测表展示预计影响键数，执行未知数量语义与MySQL旧计数保持。

修复完成后的独立复核未发现新增阻塞问题。临时Redis已核对DB0/DB2无测试键，停止进程、关闭端口并删除临时运行目录与下载包。

## 发布与后续验收

1. 主服务、engine 和前端同版本发布，先在隔离环境验证元数据库迁移权限、数据源保存及归档迁移。本轮未对真实元库运行迁移。
2. MongoDB/Redis 旧开发数据源及规则重新保存为当前契约。保留 MySQL 已有配置，不会自动清空旧数据。
3. 本轮4项审查问题及追加hash字段过期问题已修复，真实MongoDB与本地Redis回归通过；新发现的问题继续按真实证据处理。
4. 本地Windows Redis7.4的真实Lua、五类型/TTL/预算已验证；Linux、其他版本、原生cluster同槽/故障及云环境仍需单独验收，云proxy写入继续拒绝。
5. MongoDB 并发、故障注入与恢复现场仍需单独验收；快照预检查不能承诺并发严格影响数上限。
6. 新增引擎按描述目录、连接/规则契约、注册处理器和元数据适配接入，复用工单、权限、审计与结果契约；实例能力探测和自动恢复流程另行设计实现。

代码保留在当前工作分支，未提交、推送或重启服务。工作区原有 bin/ 保持原状。使用说明见 docs/USER_GUIDE.md，实施审查见 review.md。


## 2026-11-30 单一契约与公共接入完成报告

提交：`fe1434a`（已推送 `origin/dev`）。范围：engine/、src/、front/src、docs。

### 实施结果

- 契约收口：连接、规则、规则集、引擎能力目录不再有 version 字段与版本校验；不保留旧格式兼容层、双读与自动转换。`CheckRequest` / `ExecRequest` 只剩 `RuleSet *AuditRole`，原 `Rule` / `Rules` 与 `[]byte` Definition 并行通道已删除。
- 能力保留：MongoDB「按数据源绑定规则集 + DBA 硬底线」仍在。引擎侧由 `RuleSet` 现场构造 Definition 后执行 `EnforceMongoDBAApprovalRules` 与 `ValidateMongoDefinition`；`ruleset` 包与 `CoreRules.Definition` 持久化保留。
- 公共接入：引擎侧删除空 kind 兜底与 MySQL 结果特例；主程序 `dbengine` 能力化（`FieldInfo` / `IndexInfo`、`Flavor` / `RetryMode` / `Policy`、`AdvisorTables`），五种引擎统一经 `dbengine.For(dbType)` 接入；fetch 的库/表列表统一走 dbengine，删除 MySQL 内联路径；前端五种引擎按 `/fetch/engines` 目录渲染。
- 规则集导入导出：去掉 `export_version`，按结构判断（有 `definition` 走 Definition 导入，有 `audit_role` 走 envelope 导入）；历史快照统一为裸 `CoreRules` JSON。
- 界面：规则名下方展示 `mongo.*` / `redis_*` 稳定契约键标签；工单项目行动作改为与「详情」同宽的「展开 / 收起」；全站统一双主题 token、紧凑表格、可见焦点、减少动效与登录页对比度。

### 验证

| 范围 | 命令 | 结果 |
| --- | --- | --- |
| engine | `go test ./... -count=1` | 14 个有测试的包全部 ok |
| 仓库根 | `go test ./...`、`go build ./...` | 通过 |
| front | `pnpm test` | 15 个文件 / 101 项通过 |
| front | `pnpm exec vue-tsc --noEmit`、`vite build` | 通过 |
| 部署 | `http://127.0.0.1:8000` `/health` | `status: ok`，引擎 `ok` |
| 浏览器 | 规则页 / 工单列表 / 数据源表单 | 契约键标签、展开收起、目录渲染均正常 |

本轮未连接真实数据库验证；MongoDB / Redis 的真实行为证据仍以 2026-11-29 的真实环境报告为准。

### 限制与上线提示

1. **存量数据源必须显式配置 kind**：空 kind 兜底已删除，kind 为空的数据源将无法派发审核或执行。用户已明确不考虑旧版本兼容，部署前需核对 `core_data_sources` 的类型映射。
2. **旧恢复候选不再被接受**：`parseRecovery` 显式拒绝仍带 `version` 键的候选，存量 `core_rollbacks.recovery_plan` 需重新生成。
3. **历史工单记录**：新列 `execution_state` / `affected` / `affected_known` / `affect_unit` 为空时，前端回退旧的 `state` / `affect_row` 显示，历史详情不会空白。
4. **MySQL 执行结果语义变化**：MySQL 现在与 PostgreSQL / Doris 一样写入真实执行状态与影响数，不再是「未知」；前端已按记录字段判定。
5. `front/src/views/manager/rules/rules.vue:240` 的 `vue/no-dupe-keys` 为既存 lint 问题，非本轮引入。
