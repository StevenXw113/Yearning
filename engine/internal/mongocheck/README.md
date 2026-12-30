# internal/mongocheck

MongoDB 审核规则，基于命令结构与规则开关实现；使用专属 MongoDB 驱动。

[用户指南](../../../docs/USER_GUIDE.md)

## 设计目标

让 MongoDB 成为与 MySQL 对等的「数据引擎」：同一份规则集（`core_rules.definition`）、
同一套级别（error / warn / observe）、同一个规则页，规则可注册、可分级、可配参。
审核输入按引擎分别处理：MySQL / PostgreSQL 使用词法规则与真实数据库原生校验，MongoDB 使用 Extended JSON 命令。集合删除、重命名及账号权限变更按对应规则的开关和级别审核。

## 审核分层

| 层 | 位置 | 读规则集 | 作用 |
| --- | --- | --- | --- |
| 静态规则 | `engine/internal/mongocheck` | 是 | 查询、申请页检测和工单执行前复检。开关和级别由规则集控制。 |
| 运行时规则 | `engine/internal/mongocheck/runtime.go`、`rules_runtime.go` | 是 | 引擎采集拓扑、当前/预计最终集合状态和真实计划，按级别处理未知事实。 |
| 硬校验 | `engine/mongoguard`、主程序及引擎的 `mongodb.Validate` | 否 | 单条 Extended JSON 命令；查询只读白名单；改删必须带非空文档条件；禁止删库和服务端脚本。 |
| 执行期限制 | `engine/mongodb/exec.go` | 是（仅上限） | 写入前抓前镜像，并对快照文档数执行上限检查。 |

应用和引擎共用 `mongoguard.Parse`，保留 BSON 字段顺序和类型，拒绝重复文档字段和尾随内容。
查询审核和查询执行共用 `mongoguard.ValidateQuery`。变更执行的硬校验仍独立于可配级别。

## 审核模式（Mode）

Mongo 命令分两类入口，引擎必须知道自己在审哪一种：

| Mode | 入口 | 输入 | 写命令 |
| --- | --- | --- | --- |
| `write`（默认） | 申请页检测 `PUT /api/fetch/test`、工单执行前复检 | 变更命令 | 正常审核 |
| `query` | 查询页 WebSocket → 引擎 `Read` | 只读命令 | **直接拒绝**（非规则，硬拦） |

`CheckRequest.mode` 为空时按 `write` 处理，保证旧调用方行为不变。
不靠「命令名自动推断模式」：申请页里填 `find` 必须报「不是变更命令」，
而不是悄悄按查询规则放行。

## 规则注册表

```go
type Rule interface {
	Name() string            // 规则名 = AuditRole 字段名 = RuleLevels 的 key（严格 1:1）
	Desc() string            // 规则页/清单里的一句说明
	Category() Category      // security / structure / performance
	Modes() []Mode           // 适用模式（write / query 可同时适用）
	DefaultLevel() Level     // error / warn / observe（未在规则集里配级别时用它）
	Check(cfg Config, cmd *Command) []Finding
}
```

- 规则按族分文件（`rules_<族>.go`，如安全类、结构类、性能/查询类），每条规则在 `init()` 里
  `Register(...)`：重名、名称为空、级别非法、安全类默认不拦截，都直接 panic
  （与 `customrules.Register` 一致，让配置错误立刻暴露）。
- `Command` 是共享解析层：命令名（BSON 首键）、目标集合、分类、子句数组
  （`updates[]` / `deletes[]`）、`EmptyFilter()`、`Has()`（按键名递归）、`Walk()`（按值递归，
  给 `$regex` / `$in` 这类要取值判定的规则用）。规则只读它，不各自解析。
- `All()` 返回注册表里的全部规则，供 `SELF_RULES.md` 生成与 archguard 核对。

### 配置读取

`ConfigFromAPI` 将 `api.AuditRole.MongoRules` 映射到 `Config`。`configFieldKey` 去除 `Mongo` 前缀并忽略大小写和下划线，例如 `MongoForbidEmptyFilter` 对应 `cfg.ForbidEmptyFilter`。规则直接读取有类型的字段，级别覆盖保留完整规则名。

### 默认级别

- `security` 类 **必须** `error`（护栏强制），不允许通过默认值把硬安全降级；
- `structure` / `performance` 类默认 `warn`（命名规范、索引形态这类误报率较高的）；
- 规则集里显式配了 `RuleLevels[Name]` 则以配置为准（含降级为 observe 灰度）。

## 规则清单

静态规则、默认级别与开关以[生成清单](../../SELF_RULES.md)为准。`MongoMaxAffectRows` 是执行期限制，登记在 `internal/archguard` 的 `mongoExecOnly` 中。设为 `0` 只跳过规则集上限，前镜像仍受 `MaxSnapshot` 限制。

## 查询侧审核链路

查询页校验权限和查询申请后调用引擎 `Read`，引擎先按 query 模式审核，再执行原生只读命令。拦截项阻止执行，提示和观察项随查询审计保存。
引擎不可用、规则不可用或审核失败时阻断查询；主程序没有本地读取回退。
只读白名单拒绝未知命令、`aggregate` 顶层 `$out` / `$merge`，以及 `$where` / `$function` / `$accumulator`。
`explain` 的内层必须是白名单内的只读命令，查询规则检查内层命令。

## 生产规则集启用

`MongoForbidUpsert` 与 `MongoForbidMultiWrite` 在已有规则集里默认为关闭。开启后默认级别为 `error`。
可以先设为 `warn` 收集命中情况，再按数据源切换为 `error`。新的查询硬校验随应用和引擎部署生效。
多文档规则按子句限制，批次仍可包含多个单文档子句。整批写入范围需要结合同一规则集的 `MongoMaxAffectRows` 评估。

## 执行期复检

MongoDB 工单连接目标库前先完成静态规则校验；连接后重新采集运行时事实、元数据与计划，再按当前规则集以 `write` 模式复检。命中 `error` 则返回 `not_started`，保留证据；提示随执行明细记录。
`MongoMaxAffectRows` 统计执行前读到的文档。并发写入可以改变后续命中范围，静态规则与前镜像计数都无法给出事务级写入上限。

## 新增规则与验证

1. 在本包实现 `Rule`，用 `init()` 注册。补充命中、禁用和边界测试。
2. 对齐本包 `Config`、引擎 `api.MongoRules` 和主程序 `src/engine` 的 `MongoRules` 及正反向转换。`TestMongoConfigCoversAllSwitches` 与 `TestAuditRoleSelfRuleFieldsAreMapped` 分别检查配置和传输映射。
3. 在 [ruleset](../../ruleset) 核对公开的 `mongo.*` ID、模式与参数。页面按清单渲染，补充中英文文案并运行[规则页测试](../../../front/src/views/manager/rules/__tests__/rules.mongo.test.ts)。
4. 按[文档维护规范](../../../docs/DOCUMENTATION.md#生成规则清单)更新 `SELF_RULES.md`，分别运行引擎和主程序测试。

## 运行时事实、FinalMetadata 与真实计划

审核和执行前复检共用引擎内的 `mongocheck.Probe`，主程序传入连接、命令及规则。所有读取使用引擎客户端、调用上下文、连接治理与资源配额；不接收调用方伪造的事实。

`hello` 提供 standalone / replica_set / mongos、节点可写性、副本集名称和 maxWireVersion，不从连接地址猜测拓扑。`listCollections`、`listIndexes` 提供集合类型、选项、UUID 与有序索引定义，不读取业务文档。

API 复用 `Record.Plan` 保存版本为 `mongo.runtime.v1` 的 `runtime`、`current_metadata`、`final_metadata`、`plans` 和采集时间；`Record.Findings` 保留稳定规则 ID、PASS / HIT / UNKNOWN / NOT_APPLICABLE、级别、动作、原因和证据。执行明细沿用平台已有 findings / plan / rules_snapshot 字段；审核页与执行结果页可以展开查看。

| 规则 | 默认级别 | 判定 |
| --- | --- | --- |
| `MongoRequireWritable` | error | 写入目标 hello 确认可写 |
| `MongoRequireCollection` | warn | 操作前目标集合存在；create 与无集合目标的命令不适用 |
| `MongoRequireValidator` | warn | 预计最终集合具有非空验证器，validationLevel=strict、validationAction=error；缺省采用 MongoDB 默认值 |
| `MongoForbidCappedCollection` | warn | 禁止写入或变更为 capped 集合 |
| `MongoIndexCountLimit` | warn | 预计最终索引数量上限，包含 `_id`；0 关闭 |
| `MongoForbidCollectionScan` | warn | 真实获胜计划包含 COLLSCAN |
| `MongoForbidBlockingSort` | warn | 真实获胜计划或聚合阶段包含阻塞 SORT |

新规则在已有规则集中默认关闭。启用后可配置 error / warn / observe；权限不足、网络失败、缺失元数据、超出预算或不识别的计划保留 UNKNOWN。error 阻断、warn 提示、observe 留痕。UNKNOWN 不等于集合不存在或已使用索引。集合验证器规则同时检查 `bypassDocumentValidation=true`，按配置级别报告绕过行为。

FinalMetadata 表示命令成功后的预计状态，支持普通 create、隐式 insert/createIndexes 建集合、索引创建/删除、drop、renameCollection、validator/validationLevel/validationAction 等 collMod 和 convertToCapped。同名索引、不可识别的索引选择器、服务端生成索引、可能隐式建集合的 upsert、不支持的 collMod 投影保留 UNKNOWN。

计划固定请求 queryPlanner，不使用 executionStats，不执行待审核写入。find、aggregate、count、distinct、update、delete、findAndModify 保留原始 BSON 和语义参数；批量 update/delete 拆为单子句逐一解释。查询 explain 包装只审核已通过只读校验的内层命令。只遍历获胜分支和聚合阶段，不把 rejectedPlans、filter 字面量或调试文本当成扫描证据；支持经典计划、SBE 的 queryPlan 和分片获胜分支，不识别的阶段保留 UNKNOWN。SORT_MERGE 不计为阻塞 SORT。

每次 Probe 共用 10 秒预算，单次计划最多 2 秒，每批最多 32 个子计划；每集合最多 128 个索引、64 KiB 选项及 128 KiB 索引定义。超限返回 UNKNOWN。

审核后移除索引、修改集合选项或切换到从节点，会在执行前重新探测并按当前规则判定。元数据和计划是分步观察，不能提供事务隔离；FinalMetadata 以命令成功为前提。探测与写入之间仍可能发生并发 DDL 或选主，实际结果以执行回执及原有结果确认机制为准；执行未知继续保持 unknown，禁止自动重放。
