# 主程序数据引擎边界与结果契约

状态：现行接口说明。本文记录主程序引擎职责、连接、规则、结果及恢复约束。使用与升级操作见[用户指南](../../../docs/USER_GUIDE.md)，部署和历史验收见[文档导航](../../../docs/README.md)。

## 职责与调用路径

[`Engine`](engine.go) 提供连接校验与探活、规则集转换、元数据、补全、提交校验、`RequiresDBAApproval` 和执行策略。接口不包含 `Execute`。实现不得导入 handler 包，以免形成循环依赖。

连接管理调用 `ValidateConnection` / `TestConnection`；规则方言和 Definition 校验由 `RuleDialect` / `SupportsRuleDefinition` / `ValidateRuleDefinition` 提供。字段、索引、结构审阅及查询树分别调用对应接口，handler 不按 DBType 自行选择连接或拼接元数据语句。

SQL 查询通过 `OpenSQLQuery` 打开连接池，再由 `BeginSQLQuery` 在固定连接上准备会话。MySQL/PostgreSQL 返回只读事务，Doris 返回 nil 事务并在该连接上直接执行；调用方结束时回滚已有事务并丢弃连接。Doris 不套用 MySQL 只读事务。查询预检仅阻断错误级记录，警告通过既有 `audit` 字段展示并留痕。MongoDB/Redis 按公共 Policy 的查询通道选择命令执行器。

规则审核由引擎 HTTP 通道按 kind 分派。工单执行经主程序调用引擎 Exec，执行状态与恢复信息由上层保存。元数据、提交校验和查询的权限/脱敏/审计仍由对应主程序路径负责，不能从 Exec 的统一调用方式推断其他路径拥有相同职责。

完整引擎请求中的数据源统一由 `calls.DataSourceToAPI` 从持久化配置构造：先经适配层校验连接，再解密口令，携带 SourceID、connection、认证库与 TLS 字段。空密文允许空口令；非空密文解密失败时停止派发。此方法仅供服务端加载的数据源使用，不接收客户端覆盖连接信息。MongoDB/Redis 的纯静态命令规则预检只发送 kind，不需要发送凭据。

人工审批后执行、人工执行、定时执行、批次及自动任务共用工单执行链路。自动任务先原子抢占审核中的工单，再执行并收尾；成功后的流程层级更新受完成状态约束。`Policy.GlobalRowLimit` 决定是否叠加自动任务的 SQL 行数上限，`OnlineSchemaChange` 决定是否允许 gh-ost。MySQL 采用 `RetryByRemainingSQL`；Doris、PostgreSQL、MongoDB、Redis 采用 `RetryByEvidence`，先提交 unknown 保护记录，只有已有记录全部证明 not_started 时才允许重试完整命令。未声明执行保护策略的引擎禁止派发和重试。规则快照通过 `RuleSnapshot` 选取对应命名空间。

DDL 数据源列表与计数统一取 `DDLTypes` 的能力集合；列表地址搜索通过 `SourceAddressFilter` 使用各引擎实际持久化字段。字段和索引结构统一定义在本包，handler 中的别名保留原前端序列化契约。旧的通用 SQL 元数据扫描方法及独立自动任务 Exec 路径已删除。

## 规则配置

平台持久化类型为 `src/engine.AuditRole`，内部引擎 API 类型为 `engine/api.AuditRole`。两者都嵌入类型化的 `MongoRules` / `RedisRules`，并通过 `json:"mongodb"` / `json:"redis"` 输出嵌套结构。规则命名空间使用单一契约，不含版本字段；平台持久化与内部引擎 API 都按 `mongodb` / `redis` 嵌套结构读写。

| 契约 | MySQL / SQL 既有字段 | MongoDB | Redis |
| --- | --- | --- | --- |
| 平台规则 JSON | 既有顶层字段及 `RuleLevel` | `mongodb.Mongo…`、`mongodb.RuleLevel` | `redis.Redis…`、`redis.RuleLevel` |
| 内部引擎规则 JSON | 既有顶层 snake_case 字段及 `rule_levels` | `mongodb.mongo_…`、`mongodb.rule_levels` | `redis.redis_…`、`redis.rule_levels` |

使用类型映射转换每个引擎配置，不恢复逐字段扁平兼容映射。PostgreSQL 使用 `postgres` 命名空间和内部 `postgrescheck` 审核模块，不套用 MySQL 规则与执行骨架；旧 SQL 开关需按 PostgreSQL 新分类重新配置，执行保留通用自动任务行数上限的更严格约束。MongoDB / Redis 旧配置需重配，不做双格式读取。Doris 保持现有字段。Go 字段访问可使用 promoted member；composite literal 必须显式写对应命名空间结构。

高危分类统一调用 `engine/dba.Check`，提交时清除客户端审批凭据，执行前重新识别存量工单；缺失或不完整特批在连接执行数据源前阻断。普通规则级别独立保留，执行前复检不能豁免普通 error。完整约定见 [DBA 特批策略](../../../docs/engine-refactor/dba-approval.md)。

## 连接契约

`api.ConnectionConfig` 是统一连接契约，`CoreDataSource.Connection` 以 JSON 持久化，对外为 `connection`。`kind` 必须匹配数据源引擎，并且仅携带对应分支：

| kind | 引擎连接字段 |
| --- | --- |
| `mysql` / `doris` | 公共 `ip` / `port`；不接受 `connection` 对象 |
| `postgres` | `postgres.address`、`postgres.port`、`postgres.database`、`postgres.ssl_mode` |
| `mongodb` | `mongodb.address`、`mongodb.port`、`mongodb.auth_db` |
| `redis` | `redis.address`、`redis.port`、`redis.mode` |

认证与 TLS 使用公共字段，密码沿用现有加密存储，TLS PEM 使用独立字段，不移入连接 JSON。MongoDB / Redis 不回退读取旧 `IP` / `Port`（JSON 为 `ip` / `port`）、`redis_mode` 或 MongoDB 旧 `auth_database`。PostgreSQL / MongoDB / Redis 缺失连接对象或 kind 不匹配应报配置错误；这三类旧开发数据源必须重配，不读取历史连接格式、不自动迁移。公共引擎接口统一调用方式，各引擎的连接字段按上表校验。

MongoDB 连接由共享 `engine/mongoconn` 配置构造，支持裸地址、seed 列表及 `mongodb://` / `mongodb+srv://` URI。URI 不允许内嵌凭据；用户名/密码使用公共字段，非空 `connection.mongodb.auth_db` 覆盖 URI 的 `authSource`。保留受支持的 URI 连接选项，URI 中不得存放密钥。URI 中的 `retryWrites=true` 不能覆盖系统禁用写重试的设置。

Redis 连接由共享 `engine/redisconn` 配置构造。`connection.redis.mode` 必填，只接受 `standalone`、`proxy`、`cluster`；不运行 `CLUSTER INFO` 自动选择模式。standalone/proxy 使用一个端点，cluster 支持 seed 列表且仅允许 db0。proxy 当前仅支持连接测试、元数据与只读查询，引擎服务拒绝 proxy 写入；写入只支持原生 standalone 及命令全部键同槽的原生 cluster，不支持跨槽写入。配置必须反映实际连接类型，不能通过将代理标记为 standalone 绕过限制。Redis URI 的认证和数据库信息使用独立配置字段。

PostgreSQL 连接由共享 `engine/postgresconn` 构造，显式指定实际 database，工单中的库名表示 schema；不回退到默认库或同名用户库。`ssl_mode` 必填，只接受 `disable`、`require`、`verify-full`；`require` 仅加密，`verify-full` 校验证书及主机名。

CA、客户端证书及私钥使用 PEM 内容，证书与私钥必须成对。MongoDB / Redis 的数据库 TLS 校验证书链与主机名，不支持跳过校验；数据库 TLS 与主程序/引擎 HTTP 链路 TLS 分别配置。MongoDB 写重试和 Redis 命令自动重试/重定向重放均关闭。超时或网络错误可能发生在写入之后，上层也不得自动重放写入。

## MongoDB 查询预算边界

主程序查询路径通过 `boundedMongoQuery` 约束服务端首批响应：有效行数上限不超过 1000；`find` 使用 `singleBatch=true`，并收紧 `limit` / `batchSize`；`aggregate` 在管道末尾追加 `$limit`，并设置 `cursor.batchSize`。当前仅消费首批，不发起 `getMore`；剩余游标尝试通过 `killCursors` 关闭。首批可能小于行数上限，不承诺返回全部匹配结果。

查询使用至多 60 秒的客户端 context，更小的有效 `maxTimeMS` 转为更短的 context 截止时间。调用 `RunCommand` 前移除命令中的显式 `maxTimeMS`，由驱动根据截止时间生成该字段，避免重复 BSON 字段。聚合末尾追加限量不约束前序阶段的扫描量、中间结果或内存消耗。

`maxMongoQueryBytes = 16 << 20` 是原始 BSON 响应的接受限制。当前代码先读取响应并解码，再检查字节数；不得将该检查描述为网络读取、驱动缓冲区或解码内存分配的硬上限。拒绝超预算结果不意味着避免了接收与解码时的内存开销。

## Redis 快照预算边界

快照的条目数、单值及总字节数预算用于检查快照内容，不能推导出 Redis 服务端内存、网络读取、客户端分配或执行时间的硬上限。预算检查与恢复候选的完整性、事务性及并发安全是不同问题，不能用前者为后者作保证。

## 持久化及前端结果

`core_sql_records` 保留旧 MySQL 字段，并新增以下 JSON / Go 对应关系：

| JSON 字段 | Go 字段 | 语义 |
| --- | --- | --- |
| `execution_state` | `ExecutionState string` | `not_started/succeeded/failed/partial/unknown` |
| `affected` | `Affected uint64` | 数量；必须结合确定性读取 |
| `affected_known` | `AffectedKnown bool` | false 表示数量未知，不能将 0 解释为无影响 |
| `affect_unit` | `AffectUnit string` | `row/document/key` |

`partial` 表示已确认部分执行，`unknown` 表示最终结果无法确认。执行成功与数量确定性互相独立。不得仅用错误字符串或旧状态字段把 unknown 改成失败/成功，也不得用未知数量覆盖为已知零值。

详情 `/fetch/detail` 直接序列化记录。前端详情和归档共用状态/数量格式化：五种状态有明确中文文案，数量标明行/文档/键，未知数量显示“未知”。缺少新语义的 MySQL 记录继续使用 `state` / `affect_row`；新增列默认空值不应吞掉旧记录数量。MongoDB / Redis 不承诺历史格式兼容。

恢复 JSON 使用 `core_rollbacks.recovery_plan`；旧 SQL 使用 `sql`。详情回滚查询必须同时选择这两个字段，归档也应保留该列。读取恢复信息与执行恢复是两个独立操作。

## 恢复能力与安全边界

MongoDB / Redis 的恢复能力语义为 `manual_review`。能力 descriptor 只说明支持类型，不能替代实例权限检查、审批或执行前核对。返回计划只是候选，前端以转义文本只读展示，不创建自动恢复入口。当前没有恢复执行审批 API，不能将 `requires_manual_approval` 字段解释成已经实现的审批能力。

引擎服务统一出口为候选绑定 `source_id`、`source_fingerprint`、`work_id`、`database`、`created_at`、`expires_at` 和 `requires_manual_approval: true`。生成及过期时间采用 UTC，过期时间为生成后 24 小时。缺少有效源 ID 或有效连接配置时不输出候选；源指纹用于人工核对身份与配置，不保证目标数据未发生变化。到期时间仅供人工审核参考，不代表具备服务端恢复执行、审批或过期拦截能力，未过期也不构成安全恢复保证。

MongoDB 前镜像与变更之间不具备并发安全恢复保证；有计划不代表使用了事务或能整体回滚。Redis 的 TTL、并发写入和后续业务变化也会影响候选有效性。候选存在不能作为完整、原子、无损恢复的承诺。任何后续恢复应由有权限人员确认现场与审批范围；未知执行结果先核实实际写入，禁止自动重试或自动执行候选。

## 验证关注点

- 规则测试应检查嵌套字段、默认值及引擎内级别，MySQL JSON 与 Go 语义保持原样。
- 连接测试应覆盖 URI 选项、严格 TLS 及 kind 校验、拒绝 URI 内嵌凭据、必填 `connection.redis.mode`、db0 限制和禁写重试，并确认不从旧连接字段回退。
- 结果测试应覆盖五种状态、已知零值、未知数量、文档/键/行单位和旧 MySQL 默认列回退。
- 恢复展示测试应覆盖只读转义、manual_review 文案及 MongoDB / Redis 无 SQL 回滚提交入口；后端验证候选来源绑定与缺失配置时停止输出，不将人工审核要求误写为已实现的恢复执行审批 API。
