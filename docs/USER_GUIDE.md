# 数据源配置、审核与执行结果

状态：现行用户指南。[文档导航](README.md) / [引擎技术说明](../engine/README.md)。

本文说明 PostgreSQL、MongoDB、Redis 的连接配置，以及审核、查询和执行结果约定。MySQL / Doris 的接入能力见引擎说明。升级前备份平台配置与业务数据，并在测试环境重新验证数据源和规则。PostgreSQL、MongoDB、Redis 的旧连接配置不自动迁移；MongoDB / Redis 的旧扁平规则及旧执行结果格式不读取。MySQL 既有规则字段继续沿用。


## 执行失败与重试

五种数据源均在派发前保存执行保护记录。断连、超时、引擎退出、响应丢失及结果落库失败，可能发生在真实写入之后；不能确认时继续保留 `unknown`，影响数量未知也不表示 0。

仅当整次尝试及全部命令均明确为 `not_started` 时允许重试完整命令。MySQL 的剩余 SQL 续跑已移除。历史记录、部分完成、未知结果及已经执行的命令不能自动重放或跳过；由 DBA 核对目标数据、临时对象和审计后，为需要继续的变更重新提单审批。

## 审核与 DBA 特批

MySQL / PostgreSQL 审核需要连接真实数据源，使用数据库原生语法校验和不带 ANALYZE 的执行计划，审核过程不执行待审变更。连接失败、语法或不支持的语句不能通过降级规则绕过。

原生 Prepare 和 EXPLAIN 也可能在规划阶段调用数据库函数，因此审核与查询都会在原生校验前检查函数、类型和关系定义。当前只接受普通基表和允许的内置函数；视图、自定义函数及类型、PostgreSQL 行级安全策略、外部表、继承或分区表、生成列、重写规则，以及依赖自定义函数或操作符的默认值、约束或索引会阻断。PostgreSQL 在隔离的系统命名空间内规划，基表使用明确的 schema 名称。这些限制不会由 DBA 特批解除；需要此类对象时，应先由数据库管理员整理为权限受控的普通基表。

各引擎高危操作必须通过普通工单流程和 DBA 特批。特批由超级管理员或权限组授予“高危工单特批”权限的账号填写理由，保存审批人、时间和流水；拒绝或凭据不完整时不能执行。单笔、批量、重试和旧工单执行前均检查特批。

命名、注释、索引等普通规则继续按 error / warn / observe 处理。普通 error 在特批后仍阻断；高危项固定展示“DBA 特批”，特批不启用执行器尚未支持的语法或命令。范围和实现边界统一见 [DBA 特批策略](engine-refactor/dba-approval.md)。

## 工单审核入口与按钮

审批人从“审核 → 工单”进入详情；“我的工单”用于查看申请，详情中不展示“同意”。工单处于当前账号负责的审核步骤时，审核入口显示“驳回 / 同意 / 标记完成”；“同意”初始禁用，SQL 检测通过后启用。按钮和审批接口均受当前身份、步骤、状态及权限限制，不能通过切换入口取得额外审批权限。

若显示“请先在数据查询页取得该数据源的查询权限”，先按正常查询流程取得该源的查询权限，再使用对象值预览或执行计划。服务重启后应重新确认查询会话。对象结构页和读取实际值的权限不同。

## MySQL TIMESTAMP 默认值

引擎审核从同一数据源连接读取 `@@SESSION.explicit_defaults_for_timestamp`。OFF 时，未显式声明可空的 `TIMESTAMP DEFAULT NULL` 按隐式非空处理，返回 1067；可空字段应写 `TIMESTAMP NULL DEFAULT NULL`。`TIMESTAMP NOT NULL DEFAULT NULL` 及主键带 NULL 默认值会阻断。ON 时，非主键的 `TIMESTAMP DEFAULT NULL` 可通过此项检查；其他规则仍可能拒绝。

```sql
CREATE TEMPORARY TABLE _test_ts (
    modified_time TIMESTAMP NULL DEFAULT NULL
);
```

该补充校验覆盖普通/临时 CREATE 和 ALTER 字段定义，审核不执行待审变更。非字面量默认表达式由数据库原生校验，不由该补充规则模拟执行语义。

## 变更提单校验

MySQL、PostgreSQL、Doris、MongoDB、Redis 的单笔和批量变更提单均在落库前调用对应引擎完整审核，SQL 助手提单复用同一入口。审核使用服务端保存的数据源连接、目标库及生效规则，并纳入工单事务模式与自定义文本规则。直接调用提单接口仍受校验：规则加载或引擎调用失败、审核结果缺失、原生校验失败或普通 error 命中时拒绝落库；需要连接目标库的审核在连接失败时拒绝，MongoDB、Redis 按各自引擎的命令和规则能力审核。批量任一明细失败则整批拒绝。warning / observe 不阻断，只有 DBA 特批要求时可进入审批流程，普通 error 不能由特批覆盖。

SQL 和 MongoDB 命令必须与工单的 DDL/DML 类型一致，Redis 仅支持 DML 变更工单。不能通过伪装工单类型绕过权限校验。

“待 DBA 补充”的示例 SQL 保持不可执行，补充真实 SQL 时强制审核并重新审批。成功提单表示提交时审核通过，执行前仍按当时数据源状态和规则复检。

## PostgreSQL 连接

PostgreSQL 使用 `connection.kind=postgres` 与独立的 `connection.postgres` 对象：

```json
{
  "connection": {
    "kind": "postgres",
    "postgres": {
      "address": "pg.example.internal",
      "port": 5432,
      "database": "business",
      "ssl_mode": "verify-full"
    }
  }
}
```

- `database` 是实际连接的 PostgreSQL database，必须显式填写；工单和查询页的“库”选择表示该 database 内的 schema。
- `address` 只填写主机名或 IP；端口、用户名、密码、CA 和客户端证书分别填写。连接对象不能混入其他引擎命名空间，不读取旧 `ip` / `port` 兜底。
- `ssl_mode` 显式选择 `disable`、`require` 或 `verify-full`；`require` 只加密，`verify-full` 还校验证书与主机名。客户端证书和私钥成对配置。
- 编辑旧数据源后先测试连接，再验证 schema、表和查询权限。职责与接口见[引擎接入指南](engine-refactor/engine-ownership-implementation.md)，未关闭事项见[待验证清单](PENDING_VALIDATION.md)。

## MongoDB / Redis 连接

MongoDB / Redis 数据源使用 `api.ConnectionConfig` 当前契约，由 `CoreDataSource.Connection` 作为 JSON 持久化，对外字段名为 `connection`。`kind` 必须与数据源引擎一致；MongoDB 使用 `mongodb`，Redis 使用 `redis`，且只填写对应引擎的连接对象。以下为连接部分示例，认证和 TLS 使用公共字段，密码加密存储，TLS PEM 使用独立字段，不放入 `connection`：

```json
{
  "connection": {
    "kind": "mongodb",
    "mongodb": {
      "address": "mongodb://mongo-a.example:27017,mongo-b.example:27017/?replicaSet=rs0&tls=true",
      "port": 27017,
      "auth_db": "admin"
    }
  }
}
```

```json
{
  "connection": {
    "kind": "redis",
    "redis": {
      "address": "redis.example",
      "port": 6379,
      "mode": "standalone"
    }
  }
}
```

MongoDB 的地址、端口和认证库分别使用 `connection.mongodb.address`、`connection.mongodb.port`、`connection.mongodb.auth_db`；Redis 使用 `connection.redis.address`、`connection.redis.port`、`connection.redis.mode`。连接对象缺失或引擎不匹配时必须修正配置，不从旧 `IP` / `Port`（JSON 中为 `ip` / `port`）、`redis_mode` 或 MongoDB 旧 `auth_database` 字段回退补值。非 MySQL 旧开发数据源不能直接沿用旧字段，升级后请在数据源管理页重新配置并测试连接。

MongoDB 地址支持主机名/IP、逗号分隔的 seed 列表、完整 `mongodb://` 或 `mongodb+srv://` URI。裸主机默认端口为 27017；URI 自带端口及连接选项。完整 URI 示例：

```text
mongodb://mongo-a.example:27017,mongo-b.example:27017/?replicaSet=rs0&authSource=admin&tls=true
```

连接 URI 不允许内嵌用户名或密码；请使用公共 `username` / `password` 字段。MongoDB 的认证库使用 `connection.mongodb.auth_db`，非空值覆盖 URI 的 `authSource`；不要再通过旧 `auth_database` 配置。认证和 TLS 使用公共字段，密码加密存储，TLS PEM 使用独立字段，URI 中不要保存密钥，也不要在日志、截图或工单正文中暴露凭据。

Redis 模式必须显式填写在 `connection.redis.mode` 中，可选值如下：

| 模式 | 连接方式 | 数据库 | 当前能力范围 |
| --- | --- | --- | --- |
| `standalone` | 一个原生 Redis 实例端点 | 按配置选择逻辑库 | 连接测试、元数据、只读查询及受支持命令的写入 |
| `proxy` | 一个代理端点，由代理处理后端路由 | 按代理实际支持范围配置 | 连接测试、元数据及只读查询；引擎服务拒绝写入 |
| `cluster` | 原生 Redis Cluster，可提供逗号分隔的 seed 列表 | 仅 `db0` | 连接测试、元数据、只读查询；受支持命令仅在全部键位于同一槽时可写入 |

模式为空属于配置错误。系统不通过 `CLUSTER INFO` 自动探测拓扑；代理后端是集群也应选择 `proxy`，不要将代理标记为 `standalone` 来绕过写入限制。当前不支持 cluster 跨槽写入。Redis 默认端口为 6379，地址可使用主机、seed 列表或 `redis://host:port` / `rediss://host:port`。用户名、密码和数据库请填独立字段；Redis URI 不接受嵌入凭据、数据库路径或查询参数。

MongoDB 和 Redis 的 CA、客户端证书、私钥字段填写 PEM 内容；客户端证书和私钥必须成对提供。MongoDB 的 `tls=true`、Redis 的 `rediss://` 或证书配置可启用数据库连接 TLS。TLS 校验证书及主机名，不支持跳过验证；使用私有 CA 时应上传对应 CA。数据库连接 TLS 与主程序到审核引擎的 HTTP 连接配置是两条独立链路。

编辑已有数据源时，密码留空表示保留；连接测试会在服务端复用该数据源已保存的密码。数据源列表不返回密码或 TLS PEM。编辑和连接测试中，未提交的 `ca_file` / `cert` / `key_file` 保留原值，显式空字符串表示清除对应字段。更换客户端证书时应同时更新证书和私钥。

## 规则命名空间与升级重配

在规则管理页分别检查并保存 MongoDB 和 Redis 配置，包括普通规则开关、阈值与级别；高危项按 DBA 特批策略固定处理。MySQL 的规则字段和 `RuleLevel` 保持顶层结构；PostgreSQL 目前复用 SQL 规则，Doris 保持现有字段结构。

MongoDB 还可启用节点可写、目标集合存在、严格集合验证器、capped 集合限制、最终索引数量、真实全集合扫描及阻塞排序规则。审核与执行前复检均由引擎读取真实事实；审核页和执行结果页可展开查看当前元数据、预计最终状态、计划和规则证据。权限不足或无法探测时显示 UNKNOWN，按 error / warn / observe 处理。已有规则集的新开关默认关闭；预计最终状态与执行计划不提供事务隔离或实际影响数量保证。参数、预算及支持边界见 [MongoDB 规则模块](../engine/internal/mongocheck/README.md#运行时事实finalmetadata-与真实计划)。

规则管理 API / 平台持久化 JSON 将 MongoDB 和 Redis 配置分别放在 `mongodb`、`redis` 下，每个引擎拥有自己的 `RuleLevel`。规则页保存 payload 直接使用这一命名空间结构，不写入版本字段。下面仅展示结构片段，请勿用它覆盖完整规则集：

```json
{
  "RuleLevel": {},
  "mongodb": {
    "MongoForbidEmptyFilter": true,
    "RuleLevel": { "MongoForbidEmptyFilter": "error" }
  },
  "redis": {
    "RedisDeleteKey": true,
    "RuleLevel": { "RedisDeleteKey": "warn" }
  }
}
```

主程序到引擎的规则 API 同样使用 `mongodb` / `redis` 命名空间，叶子字段转成 `mongo_forbid_empty_filter` 等 snake_case 名称，级别容器为 `rule_levels`。不要将内部引擎 API 的字段名直接粘贴到规则管理 JSON。

规则只从 `mongodb` / `redis` 命名空间读取。请重新核对规则，避免误以为升级前的扁平设置仍然生效。

## 查询结果脱敏

数据源配置了非空脱敏字段列表时，MySQL / PostgreSQL / Doris 查询返回的所有单元格都会隐藏，而不是仅按结果列名匹配字段。数据库驱动不能可靠追踪别名、表达式和子查询中的字段来源，保守隐藏全部值可以避免通过重命名或拼接绕过脱敏。结果列名保留，受保护数据源的查询错误使用固定提示，避免数据库转换错误夹带原始值。

MongoDB 的同类配置会将结果压缩为固定的 `result` 列和隐藏占位值，原字段名、嵌套对象和聚合动态生成的键名均不返回。Redis 继续按其命令和字段规则脱敏。需要查看普通字段时，应由管理员分配适当的数据源权限和数据库列权限，再核对该数据源的脱敏配置。

查询页同时拒绝会话锁、用户自定义函数等无法证明无副作用的 SQL；常用内置函数仍由真实数据库负责最终语法和类型检查。MySQL / PostgreSQL 查询采用只读事务，结束后关闭物理连接，避免会话状态返回连接池。

MySQL 函数白名单保留跨版本稳定的常用内置函数，JSON 函数和窗口函数暂不接受，以避免旧数据库版本将不存在的内置函数名解析为同名存储函数。内置函数名必须直接紧跟 `(`，不能加反引号、空格或注释；例如使用 `COUNT(id)`。

## MongoDB 查询限额

MongoDB 查询页当前只展示命令响应中的首批结果，不连续执行 `getMore` 拉取完整游标。平台查询行数配置为 0 或超过 1000 时，使用 1000 作为上限；更小的有效配置继续生效。具体约束如下：

- `find` 强制 `singleBatch=true`，并将 `limit`、`batchSize` 限制在当前行数上限内；用户设置的更小正值会保留。
- `aggregate` 在管道末尾追加 `$limit`，并限制 `cursor.batchSize`。末尾限量不会限制前序阶段扫描或处理中间数据的总量，不能视为数据库计算量或内存用量的硬上限。
- 支持的查询命令会设置 `maxTimeMS`，最高为 60000 毫秒；用户更小的有效值会保留。客户端单条命令的 context 超时为 60 秒。
- 原始 BSON 响应的 bytes 接受上限为 16 MiB，超出后拒绝接受该结果。检查发生在响应已读取、解码之后，因此它不是网络接收或内存分配的硬限制，也不能保证解码过程的峰值内存低于 16 MiB。

返回结果可能少于行数上限，例如首批已达到服务端批次大小限制。页面展示不代表已遍历全部匹配文档；剩余服务端游标会尝试关闭，不自动继续翻批。较少的返回行数也不能证明查询没有扫描大量数据。

## MongoDB 写入与索引恢复边界

写入快照最多 1000 个文档、累计 BSON 16 MiB。快照检查与写入是独立操作，并发修改可能使实际影响数与预检不同；该预算不能保证并发条件下的严格影响数上限。更新恢复候选只在修改数已确认时生成，仍须人工审核。`createIndexes` 和 `dropIndexes` 均不生成恢复候选，需人工核对操作前后的索引定义。

## Redis 快照预算边界

Redis 快照的条目数、单值大小和总字节数预算用于检查快照内容，不构成 Redis 服务端内存、网络接收、客户端分配或执行时间的硬上限。不要仅因存在预算检查就认为快照不会消耗较多资源；也不要把快照采集成功当作恢复完整性或并发安全的保证。

写入前也会在WATCH内校验COPY等命令的只读源，恢复计划仅保存真正写目标的前镜像。stream等不支持类型、带字段级过期的hash在提交前拒绝；hash检查需要COMMAND INFO及版本支持时的HPEXPIRETIME只读权限，读取失败会停止写入。

## 阅读执行结果

工单详情和归档详情以执行记录的新字段展示结果；工单整体流程状态不能代替每条命令的结果。

| `execution_state` | 页面文案 | 含义 |
| --- | --- | --- |
| `not_started` | 未开始 | 该条命令尚未开始执行 |
| `succeeded` | 执行成功 | 已确认该条命令成功 |
| `failed` | 执行失败 | 已确认该条命令失败；不能据此推断整张工单已还原 |
| `partial` | 部分完成 | 已确认发生部分执行，未全部完成 |
| `unknown` | 结果未知 | 无法确认最终结果，可能已有写入 |

“影响数量”由 `affected`、`affected_known` 和 `affect_unit` 共同决定。`row` 显示“行”，`document` 显示“个文档”，`key` 显示“个键”。`affected_known=true` 且数量为 0 时显示已知零值；为 false 时显示“未知”，不能把数值字段中的 0 当作没有修改。执行成功也可能无法确定数量，执行状态与数量确定性需分别阅读。数量仅表示该执行器报告的影响，不应理解为工单涉及的全部资源数。MongoDB `update` 当前展示响应的 `n`（匹配文档数），`nModified` 用于判定能否生成恢复候选，因此匹配数不代表实际改变内容的文档数。Redis 则按数据或绝对过期时间实际改变的键计数。

旧 MySQL 记录缺少新语义时继续使用 `state` / `affect_row`；新增列的空值与默认零值不覆盖这些历史结果。

申请页的Redis静态检测只能计算去重后的可能写入目标，显示“预计影响 N 个键”。例如MSET涉及2个键时检测显示预计2；真实执行相同值、NX/XX条件未命中等情况可能实际改变0键。预计数量不能作为已确认执行结果，MySQL检测继续展示原影响行数。

连接中断、超时或 `unknown` 结果后，禁止驱动或应用自动重试写入，也不要直接重放整张工单。MongoDB 驱动写重试已关闭，Redis 命令自动重试及重定向重放已关闭。即使 URI 写入 `retryWrites=true`，也不能开启 MongoDB 写重试。请先核查现场、执行记录和业务幂等条件，再决定是否提交新的变更审批。

## 恢复候选与人工审核

“回滚语句 / 恢复计划”面板以只读文本展示返回的恢复计划 JSON；归档详情保留同类展示。MongoDB / Redis 的恢复能力按 `manual_review` 理解：计划只是候选，后续操作需人工核对并按组织流程审批。当前服务端没有恢复执行审批 API，`requires_manual_approval` 只是人工审核要求，不代表平台已有该审批或执行能力。本页面不提供 MongoDB / Redis 自动恢复按钮，也不将候选当作 SQL 回滚工单提交。

MongoDB 恢复候选没有并发安全恢复保障，也不能证明原变更处于事务中。采集前镜像与执行之间可能发生其他写入；业务约束、TTL、外部副作用及后续变更也可能让 Redis 恢复候选失效。不要仅凭前镜像或计划中存在命令，就声称可以完整、原子或无损回滚。

计划 JSON 存放在 `core_rollbacks.recovery_plan`，读取到计划不代表已经执行恢复或数据已经还原。计划中包含的候选命令不应直接自动执行；应逐项核对当前数据、目标资源、执行结果及审批范围，由有权限的人员决定后续操作。若结果未知，首先确认实际写入情况，避免用恢复操作覆盖其他并发写入。

引擎服务在统一执行出口为恢复候选绑定以下信息，再由主程序保存到 `core_rollbacks.recovery_plan`：

| 字段 | 人工审核用途 |
| --- | --- |
| `source_id` | 核对候选所属数据源 |
| `source_fingerprint` | 核对候选绑定的源身份和连接配置指纹；不是数据内容校验或并发安全证明 |
| `work_id` | 核对原变更工单 |
| `database` | 核对目标数据库 |
| `created_at` | 候选生成时间，UTC |
| `expires_at` | 生成时间加 24 小时，UTC，仅供人工审核参考 |
| `requires_manual_approval` | 固定为 true，要求按组织流程人工审核后续操作 |

缺少有效源 ID 或有效的版本化连接配置时，引擎不输出恢复候选；这不代表原写入没有发生。过期时间不触发自动恢复，也不代表服务器已实现恢复执行审批或过期拦截 API。24 小时内的候选也可能因并发写入、TTL 或配置变化而失效；没有过期不能当作安全恢复的依据。

## 隔离本地 Redis 集成验证

仓库提供真实Redis Lua与完整引擎的显式测试入口，要求一个单独用于测试的本地Redis7+实例，只接受字面地址 `127.0.0.1:端口` 或 `[::1]:端口`。Lua测试使用DB0，引擎测试使用DB0/DB2；使用随机前缀键，执行真实写入并按注册的完整键名清理，不读取应用凭据，不执行FLUSH或通配符删除。建议仅监听loopback、关闭持久化并使用独立端口。

```powershell
Set-Location C:\hub\Yearning\engine
$env:YEARNING_REDIS_TEST_ADDR = '127.0.0.1:6379'
try {
    go test ./internal/rediscmd -run '^TestRedisLuaIntegration$' -v -count=1
    go test ./internal/server -run '^TestRedisLive' -v -count=1
} finally {
    Remove-Item Env:YEARNING_REDIS_TEST_ADDR -ErrorAction SilentlyContinue
}
```

未设置该环境变量时，此集成测试会跳过。普通 Go 测试通过不能替代真实 Lua、Cluster 或云代理兼容验收。


## 隔离 MongoDB 集成验证

真实测试使用单独的连接环境变量，地址不含凭据。仅设置地址时检查连接；只有显式设置 `YEARNING_MONGO_TEST_WRITES=1` 才创建随机 `yearning_it_<24位随机ID>` 测试库并执行写入。`YEARNING_MONGO_TEST_USERS=1` 额外允许创建、授权、撤权和删除仅属于该随机库的临时用户。测试使用独立清理上下文，清理失败会令测试失败；不接受指定业务库作为写入测试目标。

`engine/internal/server/mongo_live_test.go` 覆盖引擎执行、影响数量、部分写入、快照边界、索引、权限和恢复候选回放；`engine/internal/sourceconn/mongo_live_test.go` 覆盖引擎连接和元数据发现。连接与元数据测试不代表已验证服务端持久化、审批页面或归档迁移。

示例在仓库根目录运行，按隔离实例填写无凭据地址：

```powershell
$env:YEARNING_MONGO_TEST_ADDRESS = 'mongodb://mongo-a:27017,mongo-b:27017/?replicaSet=rs0&authSource=admin'
$env:YEARNING_MONGO_TEST_AUTH_DB = 'admin'
$mongoTestCredential = Get-Credential -Message 'MongoDB 隔离测试凭据'
$env:YEARNING_MONGO_TEST_USERNAME = $mongoTestCredential.UserName
$env:YEARNING_MONGO_TEST_PASSWORD = $mongoTestCredential.GetNetworkCredential().Password
$env:YEARNING_MONGO_TEST_WRITES = '1'
$env:YEARNING_MONGO_TEST_USERS = '1'
try {
    Push-Location engine
    try {
        go test ./internal/sourceconn -run '^TestMongoLiveMetadata$' -v -count=1
        go test ./internal/server -run '^TestMongoLiveIntegration$' -v -count=1
    } finally {
        Pop-Location
    }
} finally {
    Remove-Item Env:YEARNING_MONGO_TEST_ADDRESS, Env:YEARNING_MONGO_TEST_AUTH_DB, Env:YEARNING_MONGO_TEST_USERNAME, Env:YEARNING_MONGO_TEST_PASSWORD, Env:YEARNING_MONGO_TEST_WRITES, Env:YEARNING_MONGO_TEST_USERS -ErrorAction SilentlyContinue
    $mongoTestCredential = $null
}
```
