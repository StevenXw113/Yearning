# PostgreSQL 公共引擎重构与真实验证

日期：2026-12-05（Asia/Shanghai）。参考用户提供的 postgresql-sql-audit-rule-design.md，文档内容仅作为规则设计资料。多 Pod / Minikube 工作保持暂停。

## 公共接口

- 保持 db_type=1、kind=postgres。数据源连接、规则加载、元数据、审核、查询和执行通过既有公共引擎接口接入；方言、目录与计划解释封装在 PostgreSQL 实现内部。
- connection.postgres.database 表示连接数据库，查询及工单中的库选择表示 schema。拒绝缺少独立连接配置的数据源，不回退到旧 ip/port。
- 主程序和引擎共用 engine/postgresconn 的连接、会话预算、能力复核和执行观察方法。普通 DDL/DML 由 PostgreSQL 执行器管理事务。
- lexer 用于完整拆分和保守分类，目标数据库 Parse/Describe 校验原生语法。不是完整 PostgreSQL AST；未适配或无法证明安全的结构返回 UNKNOWN，并按配置级别处理；无法安全发往数据库的语句仍不会执行原生规划。

## 规则名称、描述、级别和动作

84 条文档规则集中维护在 engine/api/postgres_catalog.json，前端和引擎共用。名称与其他数据源统一采用简短中文，例如“语句语法与边界检查”“插入列清单检查”“通配字段查询检查”；描述说明检查对象、触发条件和处理要求，去除设计文档的证据缩写。页面同时显示规则编号，搜索支持名称、编号和描述。

展示名称与持久化编号分离，当前配置使用 PostgresSyntaxValidation、PostgresSelectStar 等语义标识。PG-* 仅保留为文档引用；升级时一次性迁移已保存配置和规则历史，运行时不读取旧别名。重复的 SELECT * 参数已移除。

普通规则复用其他引擎的级别下拉和启停开关：

| 级别 | 命中动作 | 提交影响 |
| --- | --- | --- |
| error / 拦截 | DENY | 阻断 |
| warn / 提示 | WARN | 提示 |
| observe / 观察 | OBSERVE | 留存观察记录 |
| 关闭 | NOT_APPLICABLE / ALLOW，原因 RULE_DISABLED | 不应用该条普通规则 |

目录规则统一使用启停和 error/warn/observe，不设置 PostgreSQL 专属的“安全约束 / 始终开启 / 固定拦截”。高危结构操作沿用各引擎公共 DBA 特批。执行能力核验、实例健康与事务年龄的策略阻断同样遵循开关和级别；协议错误、权限错误、事务失败及执行结果未知仍如实返回失败状态。

规则保存到 postgres 命名空间。RuleLevel 与 RuleEnabled 使用当前语义标识，普通开关未配置时关闭。26 个控制参数以“参数设置”展示，说明包含默认值、建议起点、范围、单位和零值语义。拒绝未知字段、重复字段、非法级别、负数及超出范围的参数。

示例：

```json
{
  "dialect": "postgres",
  "scope": "data_source",
  "audit_role": {
    "postgres": {
      "PostgresStatementTimeoutMS": 30000,
      "PostgresLockTimeoutMS": 2000,
      "PostgresMaxAffectRows": 1000,
      "RuleLevel": {"PostgresSelectStar": "warn", "PostgresObjectGovernance": "error"},
      "RuleEnabled": {"PostgresSelectStar": true}
    }
  }
}
```

实例验收信息 PostgresCapabilityJSON 绑定真实版本、产品、system identifier、角色、会话参数摘要和有效期。开启审核证据完整性检查时，缺失、过期或漂移按该规则级别处理；拦截级别阻止执行。角色与参数改变后须重新验收。

## 审核及执行

- 原生规划前核验可信对象、类型、函数及依赖，避免 EXPLAIN 触发未经批准的函数。实例、权限、对象、统计信息、健康指标和 JSON 计划作为证据返回，不将估算影响行数当作实际写入量。
- 普通事务提交前核验整单累计实际顶层行数，以及批准的只读布尔业务验证 SQL；超预算或验证失败则回滚。业务验证 SQL 属于授权摘要的一部分。
- 审批绑定完整 SQL、数据源、凭据摘要、规则、申请人、工单及对象定义指纹。申请人不能自批；执行前再次核验，授权有效期最多 24 小时。授权字段仅由服务端签发并落库，JSON 接口不接受客户端注入，也不向客户端返回。
- 单条 CREATE INDEX CONCURRENTLY 使用独立非事务会话，核验实际索引状态；失败或取消后记录不确定结果，要求核实残留，不自动重试。
- COMMIT 断连等不确定结果记 unknown；已确认回滚记 rolled_back。保留 attempt 状态及公共持久化执行保护，禁止重放可能已写入的任务。
- 查询使用只读事务和专用执行连接，约束超时、返回行数、结果 JSON 字节及每用户并发。观察器仅取消捕获的 PID/backend_start，不终止无关阻塞会话。执行结束销毁连接。
- findings 与 plan 使用公共结果结构，落库到明细及归档；CoreSqlOrder 保存 execution_authorization。升级时需允许既有自动迁移添加这些列。

## 真实环境与验证结果

用户授权服务器 146.56.205.86 上已部署隔离 PostgreSQL 主备，路径 /home/ubuntu/yearning-postgres-validation。主库仅监听 127.0.0.1:15432，备库为 127.0.0.1:15433，通过 SSH 转发进行本地验证。数据库 yearning_pg，业务 schema app；变更、查询及复制使用独立角色。部署不会移除现有 Doris/MySQL/MongoDB/Redis 数据源。

实际版本为 PostgreSQL 19.0（Debian 19.0-2.pgdg13+1），镜像固定摘要 sha256:4ea94de574c17f0372722806c949757050fbb1cd7648410fe45d6bba275cc00e。

| 检查 | 最终结果 |
| --- | --- |
| engine: go test ./... | 全部包通过；需要独立环境的其他真实源测试按各自条件跳过 |
| 主程序 go test ./src/... ./cmd/... | 全部正式包通过；独立真实源测试按各自环境变量执行或跳过 |
| 主程序 go build ./src/... ./cmd/... | 通过 |
| 审核规则前端 Vitest | 4 文件，38 项通过 |
| 前端全量 Vitest | 21 文件：18 通过、3 失败；145 项通过、11 项失败，失败均为未修改首页测试缺少 Pinia 初始化 |
| vue-tsc / Vite release 构建 | 通过，构建保留既有组件名称冲突及大包提示 |
| 真实 PostgreSQL 引擎测试 | Full 12 + Rules 61 + Runtime 7 = 80 个子用例通过，无失败或跳过 |
| 真实公共查询入口 | 6 个子用例通过，无失败或跳过 |

真实测试覆盖普通提交、超量回滚、业务验证失败、审批及对象漂移、权限/RLS/FDW/触发器与不可信函数预规划阻断、原生计划、并发索引成功及实际无效残留、真实锁等待、唯一冲突、临时文件超限、备库只读及复制延迟、捕获后端取消与清理。

COMMIT 响应丢失用例通过 TCP 代理丢弃服务器的提交确认，再直接查询确认数据已提交；引擎仍保持 unknown，不自动重放。公共查询测试使用 yearning_query 实际角色，验证行/字节/并发预算、能力角色漂移及异常后连接清理。error/warn/observe 和规则关闭已通过真实公共审核接口验证。

本地平台、引擎和内嵌前端已更新，健康检查正常。更新前保存元数据库备份、配置备份、前端文件和旧二进制。平台通过公共 API 新增以下真实数据源；原有 7 个数据源均保留，当前共 9 个：

| 数据源 | source_id | 专用规则集 | 验证 |
| --- | --- | --- | --- |
| Remote PostgreSQL change | DS3A | PostgreSQL development change（ID 2） | 连接、schema、表、规则保存及审核通过 |
| Remote PostgreSQL query | vby8 | PostgreSQL development query（ID 3） | 连接、schema、表通过；实际角色查询已单独测试 |

两个数据源通过现有 SSH 转发访问远程私网监听端口。实例能力按角色签发 24 小时有效期，过期需复验并更新规则；不会自动延长。平台侧用新建专用规则集保存并回读 PostgresRedundantUpdate 的 error/warn/observe/关闭，再经 /api/v2/fetch/test 执行真实审核，分别得到 DENY/WARN/OBSERVE/ALLOW，且每次返回 84 个规则编号。结束后恢复基准配置，确认实际服务返回的前端资源含新的规则名称。验收结果保存在 tmp_probe/local-development/postgres-platform-verification.json。

引擎原始日志：tmp_probe/postgres-engine-live.txt，SHA-256 447db4b7ac1bbd4f78049571373dedb5be4264da43161f2bf0f32e1f56d65ad2。

公共查询日志：tmp_probe/postgres-query-live.txt，SHA-256 3bd1152e737a16a52a62968f3f673a4d73064679cc0dfa42b5bf599aa8612c4c。日志及凭据保留在忽略的临时目录，不纳入代码提交。

失效 Doris 自动化用例已清理：无数据源仍要求原生审核成功的旧断言、旧 SQL 拆分预期、无连接查询预期，以及将 Doris 写入视为可绕过 DBA 特批的自动任务断言。保留有效 Doris 单元测试及真实实例验收测试，补充自动任务阻断断言。

## 规则对照

目录覆盖是每条规则有明确策略和发现记录，不表示所有复杂命令均已实现普通执行。下表“真实专项”指本轮日志中存在该编号的专项断言；其余通过目录/静态/公共执行约束覆盖，不将其计为独立真实故障注入。

| 编号 | 展示名称 | 默认级别 / 公共审批 | 本轮证据 |
| --- | --- | --- | --- |
| PostgresSyntaxValidation | 语句语法与边界检查 | error | 真实专项 |
| PostgresObjectResolution | 对象解析检查 | error | 真实专项 |
| PostgresObjectPermission | 对象访问权限检查 | error | 真实专项 |
| PostgresSensitiveDataAccess | 敏感数据访问检查 | error | 真实专项 |
| PostgresExternalAccess | 外部文件与系统访问检查 | error | 真实专项 |
| PostgresExtensionAuthorization | 扩展能力授权检查 | error | 真实专项 |
| PostgresSecurityPolicyChange | 安全策略变更保护 | error | 真实专项 |
| PostgresSessionParameterChange | 会话参数保护 | error | 真实专项 |
| PostgresAdministrativeCommand | 管理操作保护 | error | 真实专项 |
| PostgresDynamicStatement | 动态语句检查 | error | 真实专项 |
| PostgresReadOnlySemantics | 只读语义检查 | error | 真实专项 |
| PostgresApprovalIntegrity | 审批内容一致性检查 | error | 真实专项 |
| PostgresCredentialExposure | 凭据泄露检查 | error | 真实专项 |
| PostgresAuditEvidence | 审核证据完整性检查 | error | 真实专项 |
| PostgresDestructiveDDL | 破坏性结构变更特批 | DBA 特批 | 真实专项 |
| PostgresCascadeDDL | 级联结构变更特批 | DBA 特批 | 真实专项 |
| PostgresTableRewrite | 表重写风险检查 | DBA 特批 | 真实专项 |
| PostgresDDLLockBudget | 结构变更锁预算 | error | 真实专项 |
| PostgresBlockingIndex | 建索引阻塞风险检查 | DBA 特批 | 真实专项 |
| PostgresConcurrentIndexTransaction | 并发操作事务边界检查 | error | 真实专项 |
| PostgresConcurrentIndexConflict | 并发建索引冲突检查 | DBA 特批 | 真实专项 |
| PostgresIndexValidity | 索引有效性检查 | error | 真实专项 |
| PostgresPartitionConcurrentIndex | 分区并发索引检查 | error | 真实专项 |
| PostgresConstraintScan | 约束扫描风险检查 | DBA 特批 | 真实专项 |
| PostgresConstraintValidation | 约束历史数据验证 | DBA 特批 | 真实专项 |
| PostgresUniqueConstraint | 唯一约束变更检查 | DBA 特批 | 真实专项 |
| PostgresColumnDataLoss | 字段数据损失检查 | DBA 特批 | 真实专项 |
| PostgresDefaultValueChange | 默认值变更检查 | warn | 真实专项 |
| PostgresAddedColumnRewrite | 新增字段重写风险检查 | DBA 特批 | 真实专项 |
| PostgresPartitionChange | 分区变更特批 | DBA 特批 | 真实专项 |
| PostgresIndexChange | 索引变更影响检查 | DBA 特批 | 真实专项 |
| PostgresIntegrityProtection | 数据完整性保护 | error | 真实专项 |
| PostgresStorageChange | 存储属性变更检查 | DBA 特批 | 真实专项 |
| PostgresDDLReadCost | 结构操作读取开销检查 | DBA 特批 | 真实专项 |
| PostgresMaintenanceOperation | 维护操作特批 | DBA 特批 | 真实专项 |
| PostgresObjectGovernance | 对象治理登记检查 | warn | 真实专项 |
| PostgresWritePredicate | 写入条件与范围检查 | error | 真实专项 |
| PostgresProtectedObjectWrite | 保护数据写入检查 | error | 真实专项 |
| PostgresWriteEstimate | 写入规模估算检查 | warn | 真实专项 |
| PostgresUpdateSourceUniqueness | 更新来源唯一性检查 | error | 真实专项 |
| PostgresConflictWrite | 冲突写入语义检查 | error | 真实专项 |
| PostgresInsertColumnList | 插入列清单检查 | error | 真实专项 |
| PostgresKeyColumnChange | 关键字段变更检查 | warn | 真实专项 |
| PostgresWriteSideEffect | 写入副作用检查 | error | 真实专项 |
| PostgresBatchWritePressure | 批量写入压力检查 | warn | 真实专项 |
| PostgresWriteTransactionBudget | 写入事务预算 | warn | 真实专项 |
| PostgresRedundantUpdate | 无效更新检查 | warn | 真实专项 |
| PostgresReturningOutput | 变更结果输出检查 | error | 真实专项 |
| PostgresImportQuality | 批量导入质量检查 | error | 真实专项 |
| PostgresSkipLockedSemantics | 跳过锁定行语义检查 | warn | 真实专项 |
| PostgresBatchRecovery | 批次恢复断点检查 | warn | 真实专项 |
| PostgresPersistentCTID | 持久化 CTID 检查 | error | 真实专项 |
| PostgresSequenceSideEffect | 序列副作用检查 | error | 真实专项 |
| PostgresRepeatedRowWrite | 同一行重复写入检查 | error | 真实专项 |
| PostgresUnknownWriteRetry | 未知写入结果重试保护 | error | 目录与静态/公共约束 |
| PostgresPreCommitValidation | 提交前业务校验 | error | 真实专项 |
| PostgresScanCost | 扫描开销预算 | warn | 真实专项 |
| PostgresIndexPredicate | 索引条件匹配检查 | warn | 真实专项 |
| PostgresJoinExpansion | 连接结果膨胀检查 | warn | 真实专项 |
| PostgresRepeatedPlanWork | 计划重复计算检查 | warn | 真实专项 |
| PostgresIntermediateResult | 中间结果规模检查 | warn | 真实专项 |
| PostgresPartitionPruning | 分区裁剪检查 | warn | 真实专项 |
| PostgresPagination | 分页与返回规模检查 | warn | 真实专项 |
| PostgresSelectStar | 通配字段查询检查 | warn | 真实专项 |
| PostgresRowLockQuery | 行锁查询检查 | error | 真实专项 |
| PostgresRecursiveExpansion | 递归与展开规模检查 | warn | 真实专项 |
| PostgresParameterPlan | 参数计划差异检查 | warn | 真实专项 |
| PostgresStatisticsFreshness | 统计信息时效检查 | warn | 真实专项 |
| PostgresRemoteRead | 远端读取开销检查 | error | 真实专项 |
| PostgresOptimizationBarrier | 优化屏障检查 | warn | 真实专项 |
| PostgresQueryResourceBudget | 查询资源预算 | warn | 真实专项 |
| PostgresQueryRuntimeLimit | 查询运行时限制 | error | 真实专项 |
| PostgresQueryTargetHealth | 查询目标健康检查 | warn | 真实专项 |
| PostgresUpstreamCost | 上游计算开销检查 | warn | 真实专项 |
| PostgresSessionTimeout | 会话超时保护 | error | 真实专项 |
| PostgresTransactionBoundary | 平台事务边界保护 | error | 真实专项 |
| PostgresTransactionAge | 事务与快照时限 | error | 真实专项 |
| PostgresLockWait | 锁冲突与等待检查 | error | 真实专项 |
| PostgresTransactionFailure | 事务失败处理 | error | 真实专项 |
| PostgresInstanceHealth | 实例健康检查 | error | 真实专项 |
| PostgresCancellationCleanup | 取消后事务清理 | error | 真实专项 |
| PostgresCommitOutcome | 提交结果确认 | error | 真实专项 |
| PostgresDuplicateExecution | 重复执行保护 | error | 目录与静态/公共约束 |
| PostgresSessionIsolation | 执行会话隔离 | error | 真实专项 |

## 验证边界

- 本轮真实验收针对上述 PostgreSQL 19.0 主备；代码限制版本 15—19，不等于各版本或云兼容内核均已验收。
- CTE、动态 SQL、维护命令、RLS/视图/FDW/分区等缺少可信适配的结构会被阻断。覆盖其风险规则不等于支持这些命令的普通执行。
- 健康接入包含活动会话、事务/快照、归档和复制证据；没有实现宿主机 CPU/IO 采样或单任务 WAL 硬配额，不宣称 PostgreSQL 提供单查询 CPU 硬上限。
- 业务恢复来源为平台登记引用，未替代真实备份恢复演练。顶层影响行数不代表所有 WAL、触发器、序列或外部副作用。
- 查询字节上限按已读取结果 JSON 计量，不是协议层单字段内存硬上限。每用户并发当前为进程内控制，多 Pod 共享配额暂未实现。
- 本轮已部署真实 PostgreSQL、更新本地平台并登记两个数据源。尚未做两个真实平台账号之间的完整页面工单审批发布验收；审批绑定和执行通过单元测试及真实引擎执行分别验证。前端 release 产物位于 tmp_probe/postgres-front-dist，并已嵌入本地服务。
- 前端全量测试的 11 项首页失败定位为 getActivePinia() 无活动实例，本轮未修改对应首页实现和测试。规则、数据源及其他相关专项通过，不将全量前端套件记作通过。
