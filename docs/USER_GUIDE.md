# MongoDB / Redis 配置与执行结果

本文说明当前 MongoDB / Redis 数据源、规则、查询和结果契约。升级前请备份平台配置与业务数据，并在测试环境重新验证数据源和规则。非 MySQL 旧开发数据源必须重新配置；MongoDB / Redis 历史连接配置、扁平规则及旧执行结果格式不提供兼容读取或自动迁移。MySQL 既有扁平规则和旧结果列继续保留。

## 数据源连接

MongoDB / Redis 数据源使用 `api.ConnectionConfig` 版本 1 契约，由 `CoreDataSource.Connection` 作为 JSON 持久化，对外字段名为 `connection`。`version` 必须为 `1`，`kind` 必须与数据源引擎一致；MongoDB 使用 `mongodb`，Redis 使用 `redis`，且只填写对应引擎的连接对象。以下为连接部分示例，认证和 TLS 使用公共字段，密码加密存储，TLS PEM 使用独立字段，不放入 `connection`：

```json
{
  "connection": {
    "version": 1,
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
    "version": 1,
    "kind": "redis",
    "redis": {
      "address": "redis.example",
      "port": 6379,
      "mode": "standalone"
    }
  }
}
```

MongoDB 的地址、端口和认证库分别使用 `connection.mongodb.address`、`connection.mongodb.port`、`connection.mongodb.auth_db`；Redis 使用 `connection.redis.address`、`connection.redis.port`、`connection.redis.mode`。连接对象缺失、版本不支持或引擎不匹配时必须修正配置，不从旧 `IP` / `Port`（JSON 中为 `ip` / `port`）、`redis_mode` 或 MongoDB 旧 `auth_database` 字段回退补值。非 MySQL 旧开发数据源不能直接沿用旧字段，升级后请在数据源管理页重新配置并测试连接。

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

在规则管理页分别检查并保存 MongoDB 和 Redis 配置，包括开关、阈值与级别。MySQL 的规则字段和 `RuleLevel` 保持顶层结构；PostgreSQL 目前复用 SQL 规则，Doris 保持现有字段结构。

规则管理 API / 平台持久化 JSON 将 MongoDB 和 Redis 配置分别放在 `mongodb`、`redis` 下，每个引擎拥有自己的 `RuleLevel` 和 `version`。非空命名空间必须使用 `version: 1`，未知版本会被拒绝；空命名空间可以按 `version: 0` 保存，但不能用于该引擎执行。规则页默认对象及保存 payload 为 MongoDB / Redis 补齐 `version: 1`。下面仅展示结构片段，请勿用它覆盖完整规则集：

```json
{
  "RuleLevel": {},
  "mongodb": {
    "version": 1,
    "MongoForbidEmptyFilter": true,
    "RuleLevel": { "MongoForbidEmptyFilter": "error" }
  },
  "redis": {
    "version": 1,
    "RedisForbidDangerous": true,
    "RuleLevel": { "RedisForbidDangerous": "error" }
  }
}
```

主程序到引擎的规则 API 同样使用 `mongodb` / `redis` 命名空间，叶子字段转成 `mongo_forbid_empty_filter` 等 snake_case 名称，级别容器为 `rule_levels`。不要将内部引擎 API 的字段名直接粘贴到规则管理 JSON。

旧顶层 MongoDB / Redis 字段及级别不会再作为兼容来源读取。请重新核对规则，避免误以为升级前的扁平设置仍然生效。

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

2026-11-29已在临时Windows便携Redis7.4.0实测五类型、默认1000键/10000元素/1 MiB值/16 MiB累计预算、TTL、COPY源拒绝、字段过期拒绝及候选RESTORE，完整引擎的DB与规则验证也通过。hash字段过期用例需要Redis7.4+，旧版本显式跳过该用例。该验证不代表Linux、Cluster或云环境认证，详见 [真实Redis报告](engine-refactor/redis-live-fixes-2026-11-29.md)。

## 隔离 MongoDB 集成验证

真实测试使用单独的连接环境变量，地址不含凭据。仅设置地址时检查连接；只有显式设置 `YEARNING_MONGO_TEST_WRITES=1` 才创建随机 `yearning_it_<24位随机ID>` 测试库并执行写入。`YEARNING_MONGO_TEST_USERS=1` 额外允许创建、授权、撤权和删除仅属于该随机库的临时用户。测试使用独立清理上下文，清理失败会令测试失败；不接受指定业务库作为写入测试目标。

`engine/internal/server/mongo_live_test.go` 覆盖引擎执行、影响数量、部分写入、快照边界、索引、权限和恢复候选回放；`src/model/mongo_live_test.go` 覆盖主服务加密口令连接和元数据发现。连接与元数据测试不代表已验证服务端持久化、审批页面或归档迁移。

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
    go test ./src/model -run '^TestMongoLiveMetadata$' -v -count=1
    Push-Location engine
    try {
        go test ./internal/server -run '^TestMongoLiveIntegration$' -v -count=1
    } finally {
        Pop-Location
    }
} finally {
    Remove-Item Env:YEARNING_MONGO_TEST_ADDRESS, Env:YEARNING_MONGO_TEST_AUTH_DB, Env:YEARNING_MONGO_TEST_USERNAME, Env:YEARNING_MONGO_TEST_PASSWORD, Env:YEARNING_MONGO_TEST_WRITES, Env:YEARNING_MONGO_TEST_USERS -ErrorAction SilentlyContinue
    $mongoTestCredential = $null
}
```

2026-11-29的扩展真实测试曾复现BSON int64恢复为int32的类型变化，已改为canonical Extended JSON并重新通过完整真实MongoDB套件，包含 `RecoveryPreservesBSONInt64`。离线测试也覆盖数字_id、日期、Decimal128、二进制和嵌套文档等类型。常规测试未配置真实地址时会跳过真实用例，不能将常规测试通过视为完整恢复认证。首次失败与修复追踪见 [MongoDB审查记录](engine-refactor/mongodb-live-review-2026-11-29.md) 及 [修复报告](engine-refactor/redis-live-fixes-2026-11-29.md)。
