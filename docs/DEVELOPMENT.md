# Yearning 本地开发与测试

主程序、Echo Web 和引擎是三个独立的 Go 模块，需要分别启动。以下命令从仓库根目录执行。Go 版本见 [go.mod](../go.mod) 和 [engine/go.mod](../engine/go.mod)，Node.js、pnpm 和契约生成见[前端说明](../front/README.md)。

## 准备配置和页面

1. 首次开发将 [conf.toml.template](../conf.toml.template) 复制为 `conf.toml`，已有配置直接编辑。`[Mysql]` 指向已有的隔离 MySQL 元数据库（utf8mb4）。
2. 用 `openssl rand -base64 32` 生成 `[General].SecretKey`，也可用 `SECRET_KEY` 覆盖。该密钥用于 JWT 签名和数据源口令加密，妥善备份，不要提交。
3. `RpcAddr` 与引擎监听地址保持一致，示例为 `127.0.0.1:13307`。启用认证时，`RpcToken` 与引擎的 `ENGINE_AUTH_TOKEN` 必须相同。
4. API 编译不依赖前端资源。按[前端构建说明](../front/README.md#常用命令)构建 `front/dist/`，交由独立 Echo Web 提供。

## 启动联调

**仅首次使用空平台库**时运行 `go run . install -c conf.toml`，启动前必须配置[统一 SSO 与首批管理员](SSO_HTTP.md)或[常驻本地管理员](SSO_HTTP.md#常驻本地管理员)。已有平台库先备份元数据和密钥，启动时由持锁主实例升级。迁移失败先核对日志和字段冲突，勿重复初始化。`migrate` 仅用于特定旧结构的破坏性修复。

在两个终端分别运行：

```sh
# 终端 1：独立引擎
cd engine
go run ./cmd/engine -addr 127.0.0.1:13307
```

```sh
# 终端 2：主程序
go run . run -c conf.toml -p 8000
```

后端只提供 API。开发预览在 `front/` 启动 `pnpm dev`；正式 HTTPS 行为用 `web/` 联调。原生部署可通过 `YEARNING_BIND_IP=127.0.0.1` 约束 API 监听地址。

### Windows 受管实例：HTTPS 分离部署

先在 `front` 执行 `pnpm run build`，再从仓库根运行 `./scripts/deploy-local-dev.ps1`。常驻管理员的 `[LocalAdmin].Origin` 应设为 `https://127.0.0.1:8443`。准备好 `.runtime/local-dev/https/server.pem` 和 `server-key.pem`（开发证书需匹配 `127.0.0.1`，不要提交）。在独立终端运行：

```powershell
./scripts/run-local-web.ps1 -ValidateOnly
./scripts/run-local-web.ps1
# 另一终端验证 TLS 及页面
./.runtime/local-dev/https/yearning-web.exe -config .runtime/local-dev/https/web.toml -check
```

入口为 `https://127.0.0.1:8443/front/`。脚本不修改系统信任库，不停止占用端口的进程。生产见 [Echo Web](DEPLOY_LINUX.md#6-echo-web)。

| 现象 | 排查方法 |
| --- | --- |
| 页面空白 | 核对 `StaticDir` 和 `front/dist` 产物。 |
| 主程序未就绪 | 检查密钥、平台库和实例锁。`/livez` 表示存活，`/readyz` 仅主实例就绪时返回 200。多副本见[单主多备](DEPLOY_K8S.md#51-可选单主多备自动接管)。 |
| 引擎拒绝连接或认证失败 | 核对引擎 `/healthz`、`RpcAddr`、令牌及 TLS 配置。指标见[可观测性](OBSERVABILITY.md)。 |
| 探活成功但审核或执行失败 | 从引擎检查目标地址、集群返回的节点地址和账号权限。容器内 `127.0.0.1` 指向自身。 |

## 构建与检查

在根目录、`web/` 和 `engine/` **分别**运行以下命令。根模块的 `./...` 不包含另外两个模块。

```sh
go mod download
go build ./...
go vet ./...
go test ./...
```

HBase 网关默认关闭。[安全网关](../engine/hbase-gateway/README.md)使用 Java 11 和 HBase 2.5.11。[接入指南](engine-refactor/hbase-datasource-design.md)列出回环与隔离实机测试，生成客户端见[绑定说明](../engine/internal/hbasethrift/README.md)。

以下集成用例需要隔离、可写的 MySQL。归档测试的变量拼写为 `YEARING_TEST_META_DSN`，锁测试也接受该变量。未配置时会跳过，跳过不代表通过：

```bash
YEARING_TEST_META_DSN="$ISOLATED_META_DSN" \
  go test ./src/service/ -run 'TestArchiveOnce|TestAcquireInstanceLock' -count=1
```

可复用环境：[数据源 Compose](../docker/source-validation/README.md)、[Doris 开发实例](../docker/doris/README.md)、[拓扑切换](../docker/topology-validation/README.md)、[执行中断](../docker/execution-validation/README.md)。不要复用生产源、共享账号或在文档中保存环境凭据。

## 隔离环境功能测试

`tools/ftest` 是端到端功能测试：走真实链路（主程序 HTTP/WS → 审核引擎 HTTP → 目标库），
断言直接读元数据库与目标库核对。测试会创建工单、修改配置及目标数据，只允许在可销毁的隔离环境运行。先按工具参数准备测试身份、流程和测试表。

```bash
go run ./tools/ftest \
  -base http://127.0.0.1:8000 \
  -meta-dsn "$ISOLATED_META_DSN" \
  -target-dsn "$ISOLATED_TARGET_DSN" \
  -source-id "$TEST_SOURCE_ID" -schema demo -table users -id-column id
```

- 测试覆盖鉴权、审批、执行、项目子工单顺序、查询、规则与权限。结果需同时核对接口、目标数据和审计。
- 测试会保留带 `FT-` 标记的工单。测试结束后核对临时设置是否恢复；不要将结果视为生产环境验收。
- 退出码：0=全部通过，1=有用例失败，2=参数/环境问题

### 变更提单审核边界

在仓库根目录运行 `TestChangeSubmissionAudit` 可离线验证五种数据源的单笔、批量，以及 SQL 助手入口的审核阻断、规则读取失败、warning、observe 和工单类型边界；另覆盖批量后项失败时整批不落库，以及拒绝旧客户端的示例工单提交。该套件使用 HTTP 引擎替身验证主程序边界，不代替各数据源的真实规则和执行验收。

`TestMySQLSubmissionLive` 连接专用 MySQL 测试实例，切换并恢复全局 `explicit_defaults_for_timestamp`，验证 ON/OFF、普通/临时建表和单笔/批量直接提单。测试会创建随机测试库、临时规则及数据源，结束时删除；有效提单通过接口撤销，平台工单和审计保留。仅用于可修改全局参数、没有其他写入任务的专用实例。

PowerShell（起始目录：仓库根目录）：

```powershell
go test ./src/handler/personal -run '^TestChangeSubmissionAudit$' -count=1
$env:YEARNING_ACCEPTANCE_CONFIG = '<受保护的测试配置绝对路径>'
$env:YEARNING_MYSQL_SUBMISSION_SOURCE = '<专用 MySQL 数据源 ID>'
$env:YEARNING_ACCEPTANCE_URL = 'http://127.0.0.1:8000'
go test ./src/acceptance -run '^TestMySQLSubmissionLive$' -count=1 -v
```

未设置 `YEARNING_ACCEPTANCE_URL` 时，测试在当前源码中启动临时 HTTP 服务并连接配置中的真实引擎；设置后验证指定的已部署实例。配置文件应使用相同元数据库与密钥，凭据不写入命令或结果附件。

`TestChangeSubmissionLive` 对 PostgreSQL、Doris、MongoDB、Redis 使用明确选定的 `test` 数据源及目标库，先验证真实连接，再通过单笔和批量 HTTP 提单检查正常放行、普通 error 和工单类型不匹配。测试临时创建并删除源与规则副本，有效工单通过接口撤销并保留审计；审核不得创建目标表、集合或键。PostgreSQL 使用专门的语法、对象、类型和谓词规则配置，此入口不代替实例运行能力或执行验收。MongoDB 使用强制保留 DBA 底线的 Definition 规则集。

```powershell
$env:YEARNING_ACCEPTANCE_CONFIG = '<受保护的测试配置绝对路径>'
$env:YEARNING_ACCEPTANCE_URL = 'http://127.0.0.1:8000'
$env:YEARNING_CHANGE_SUBMISSION_TARGETS = '[{"source_id":"<PostgreSQL 测试源>","database":"app"},{"source_id":"<Doris 测试源>","database":"<测试库>"},{"source_id":"<MongoDB 测试源>","database":"<有目录读取权限的测试库>"},{"source_id":"<Redis 测试源>","database":"db3"}]'
go test ./src/acceptance -run '^TestChangeSubmissionLive$' -count=1 -v
```

### 故障重验

故障验证使用专用测试数据源、随机表/集合/键及独立元数据库；测试账号须有创建、删除隔离库和创建触发器的权限。Redis Cluster 的主节点退出测试只接受 `yearning-source-validation` Compose 项目。不要并行启动多个完整实库套件，按目标库原有连接规格运行。

| 入口 | 验证范围 |
| --- | --- |
| 引擎 `internal/osc` 的 live 测试 | 正常/强制退出、启动对账、控制库/目标库分区、响应丢失、落库失败、跨实例取消和接管竞争 |
| 引擎 `TestExecutionAcknowledgementFaultsLive` | MySQL COMMIT、Doris INSERT、MongoDB UPDATE 的真实确认包丢失及提交后分区，核对只写入一次和 unknown |
| 引擎 `TestPostgresRuntimeLive`、`TestPostgresFullLive` | 提交确认丢失、回滚、锁等待、取消、临时文件预算、会话销毁、只读副本和复制延迟 |
| 引擎 `TestRedisLostAcknowledgementLive`、`TestRedisClusterFailoverLive` | EXEC 确认丢失、真实主节点退出及提升，新操作写入与失败操作不重放 |
| 主程序 `TestExecutionPersistenceFaultsLive` | 真实目标写入、保护/结果/审计落库失败、响应丢失、12 路抢占竞争；独立引擎派发前及提交后强制退出 |
| 独立脚本 `docker/execution-validation/run.py` | 五种引擎原生命令在途时强制退出引擎，主程序硬退出叠加元数据库不可用；核对目标数据、unknown、审计及防重放 |
| 主程序 `TestExecutionTopologyLive` | 隔离 MySQL GTID 主从、PostgreSQL 流复制、MongoDB 副本集及 Doris FE/BE 拓扑切换，核对数据、unknown、防重放及平台审计 |
| 主程序 `TestOSCConfirmationAtomicAndIdempotentLive` | 平台状态与审计原子确认、并发确认及 SQL 修订绑定 |

PowerShell，仓库根目录；连接凭据由受保护配置或当前进程环境提供：

```powershell
$env:YEARNING_FAULT_CONFIG = '<专用测试配置绝对路径>'
$env:YEARNING_FAULT_WORKFLOW_TARGETS = '<测试目标 JSON 绝对路径>'
$env:YEARNING_FAULT_ENGINE_BINARY = '<本地引擎可执行文件绝对路径>'
# YEARNING_OSC_TEST_DSN 从受保护配置加载，指向可创建隔离库的专用 MySQL。
go test ./src/handler/order/audit -run '^TestExecutionPersistenceFaultsLive$' -count=1 -v -timeout=8m
```

目标 JSON 为 `[{"source_id":"<测试源 ID>","database":"<测试库/schema/db0>"}]`。测试拒绝生产源和未标记 `test` 的源；元数据库为每次运行新建的隔离库。引擎进程退出用例仅终止测试自行启动的 loopback 子进程；不终止共享部署。进程退出覆盖派发前和真实提交后、平台结果落库前，不代表已验证所有执行阶段的进程崩溃。

确认包故障测试在 `engine/` 运行，`YEARNING_EXECUTION_FAULT_TARGETS` 指向受保护 JSON 数组，每项包含公共契约 `source` 和 `database`，支持 MySQL、Doris、MongoDB 的明文 loopback 测试端点：

```powershell
go test ./internal/server -run '^TestExecutionAcknowledgementFaultsLive$' -count=1 -v -timeout=3m
```

PostgreSQL 和 Redis 使用上述独立协议故障入口。TCP 代理证明指定确认包窗口下的行为，不能替代数据库真实拓扑切换、Kubernetes 网络故障或生产规格容量验证。未配置环境导致的 skip 单独列出，不能计为真实故障通过。

原生命令在途退出使用[独立进程故障入口](../docker/execution-validation/README.md)。MongoDB 记录 `currentOp` 的目标 UPDATE，Redis 等待事务命令全部入队后记录阻塞的 EXEC，Doris 记录 INSERT SELECT 的连接 ID，并用重复键表检测重复写入。前镜像超时、派发前退出和提交后退出分别核对，不能互相替代；Redis 原子应用内部的不可观察窗口及适用范围见该入口说明。

真实拓扑切换使用[独立 Compose 入口](../docker/topology-validation/README.md)，按引擎顺序创建、切换并销毁隔离节点。MySQL、PostgreSQL、Doris 切换后显式使用新端点，MongoDB 使用副本集发现；不能据此认定所有引擎均已支持自动主节点路由。主程序主备切换另见[专项验证要求](PENDING_VALIDATION.md)。

### Redis 与 MongoDB 隔离集成测试

#### Redis

在仓库根目录运行 PowerShell 示例。使用独立的本地 Redis 7+ 测试实例，只接受字面地址 `127.0.0.1:端口` 或 `[::1]:端口`。Lua 测试使用 DB0，引擎测试使用 DB0/DB2；使用随机前缀键，执行真实写入并按注册的完整键名清理，不读取应用凭据，不执行 FLUSH 或通配符删除。建议仅监听 loopback、关闭持久化并使用独立端口。

```powershell
Push-Location engine
$env:YEARNING_REDIS_TEST_ADDR = '127.0.0.1:6379'
try {
    go test ./internal/rediscmd -run '^TestRedisLuaIntegration$' -v -count=1
    go test ./internal/server -run '^TestRedisLive' -v -count=1
} finally {
    Pop-Location
    Remove-Item Env:YEARNING_REDIS_TEST_ADDR -ErrorAction SilentlyContinue
}
```

未设置该环境变量时，此集成测试会跳过。普通 Go 测试通过不能替代真实 Lua、Cluster 或云代理兼容验收。

#### MongoDB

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

## 历史编号维护工具

以下工具不是安装或升级步骤。只在存在相应旧编号时评估使用。先停止所有写入并备份，检查当前版本新增的关联表、外部引用和执行证据，在隔离副本上预演并逐项核对。两者默认只预演，`-apply` 才会写库，不能假定覆盖所有下游引用。

在仓库根目录运行（Bash）：

```bash
go run ./tools/shorten-source-id -meta-dsn "$ISOLATED_META_DSN"
go run ./tools/renumber-orders -meta-dsn "$ISOLATED_META_DSN"
```

- [数据源 ID 工具](../tools/shorten-source-id)：处理旧 UUID。核对工单、自动任务的 `source_id`。新建数据源由 `factory.NextSourceId()` 分配短 ID。
- [工单编号工具](../tools/renumber-orders)：处理旧随机编号。核对工单、批次、查询记录、回滚、流程、评论和外部链接。

## 工单编号规则

`factory.OrderNo(id, seq)` 在 `seq=0` 时返回自增 ID。普通工单用自身 ID；项目用首条子工单 ID 作为 `batch_id`，子工单按提交顺序追加 `-1`、`-2` 等序号。

列表按批次首次出现的位置聚合，批内按 ID 升序。编号搜索精确匹配工单号或项目下的全部子工单。
