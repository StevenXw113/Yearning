# Yearning 本地开发与测试

状态：现行开发指南。相关入口见[文档导航](README.md)，文档更新遵循[维护规范](DOCUMENTATION.md)。

从仓库根目录开始，除非另有说明。`front/` 是 Vue 前端，`src/` 是主程序，`engine/` 是独立 Go 模块和独立服务。根模块通过 `replace` 引用同版引擎契约，不会自动启动引擎进程。调用关系见[架构索引](engine-refactor/README.md)。

联调顺序：准备平台 MySQL 和配置 → 下载依赖并准备内嵌页面 → 在空库初始化一次 → 在单独终端按第 8 节启动引擎 → 按第 7 节启动主程序。开发前端时可另开 Vite，见[前端说明](../front/README.md)。

---

## 1. 环境准备

| 依赖 | 版本 | 用途 |
|---|---|---|
| Go | 两个 `go.mod` 均声明 `go 1.27.4` | 主程序、工具和引擎 |
| MySQL | 示例使用 8.0，字符集 **utf8mb4** | 元数据存储（工单、用户、权限等） |
| Node.js + pnpm | Node.js 24、`pnpm@12.15.0`，与 `front/package.json` 对齐 | 前端安装与构建 |
| 独立引擎 | 与主程序同一版本 | 业务源探活、元数据、审核、读取与执行 |

### 1.1 检查工具链

```powershell
go version
node --version
pnpm --version
```

### 1.2 启动 MySQL（可选）

```powershell
# 先在当前会话设置 MYSQL_ROOT_PASSWORD，再运行（示例仅用于本地开发）
docker run -d --name yearning-mysql -e MYSQL_ROOT_PASSWORD=$env:MYSQL_ROOT_PASSWORD -e MYSQL_DATABASE=Yearning_go -p 127.0.0.1:3306:3306 mysql:8.0 --character-set-server=utf8mb4 --collation-server=utf8mb4_general_ci --default-authentication-plugin=mysql_native_password
```

若用系统 MySQL，请自行确认库与字符集。

---

## 2. 配置文件

配置文件不提交仓库（`.gitignore` 已忽略 `conf.toml`），首次需从模板复制：

```powershell
if (Test-Path conf.toml) { throw '已有配置，请直接编辑，不要覆盖' }
Copy-Item conf.toml.template conf.toml
```

按 [conf.toml.template](../conf.toml.template) 填写本地配置：

- `[Mysql]`：本机数据库连接。
- `[General].SecretKey`：**必须替换为随机字符串（建议 ≥ 32 字符）**。代码已强制拒绝使用模板占位值启动，否则进程直接退出。
  - 生成：PowerShell 下
    ```powershell
    openssl rand -base64 32
    ```
  - 或用 Python：`python -c "import secrets;print(secrets.token_hex(32))"`
  - 也可通过环境变量 `SECRET_KEY` 注入（优先级高于配置文件）。
- `[General].RpcAddr`：本地联调请改为 `127.0.0.1:13307`，与第 8 节引擎监听地址一致。

其他常用 `[General]` 配置（详见 `conf.toml.template` 注释）：

| 配置 | 默认 | 说明 |
|---|---|---|
| `RpcToken` | 空 | 引擎共享访问令牌；与引擎 `-auth-token`/`ENGINE_AUTH_TOKEN` 一致即启用认证（跨不完全可信网络部署必须启用） |
| `RpcTLSCA` / `RpcTLSCert` / `RpcTLSKey` | 空 | 引擎通道 TLS / mTLS（证书生成：`engine/scripts/gen-tls-certs.sh`） |
| `SuperUsers` | 空 | 额外超管名单（逗号分隔；`admin` 恒为超管） |
| `CorsOrigins` | 空 | 逗号分隔的 HTTP(S) 来源，如 `https://ui.example.com,http://localhost:5173`。空字符串或单独的 `*` 表示通配；生产环境建议显式列出来源。仅空白或逗号、混用通配与来源、带路径的配置会阻止启动 |
| `DisableInstanceLock` | false | 持久队列和定时任务依赖 MySQL 会话锁，设为 `true` 会拒绝启动。单主多备用环境变量 `YEARNING_STANDBY` 配置 |
| `ExecTimeoutMinutes` | 5 | 单工单引擎执行超时（0 = 不限） |
| `SelfHealHours` | 6 | 执行中(status=3)僵尸工单自愈阈值小时数（0 = 关闭） |
| `ArchiveDays` | 0 | 历史归档天数（0 = 关闭；归档数据经 `/api/v2/record/archive` 查询） |

> 同一主密钥同时用于 JWT 签名与数据源口令加密，泄露等同交出全部数据库凭据，请妥善保管、勿提交仓库。

---

## 3. 准备 Go 内嵌页面

前端源码在本仓库 **`front/`**，构建产物由 `front` 编译产出。`src/service/yearning.go` 通过 `go:embed` 把下列目录内嵌进可执行文件：

- `src/service/dist/` —— 主前端页面（`/`、`/front`）

> **为什么产物要放到 `src/service/dist/`？** Go 的 `//go:embed` 只能引用声明它的 `.go` 文件所在目录的子目录，**不能引用 `../front/dist`**。因此前端在 `front/` 编译产出后，还需拷贝进 `src/service/dist/` 才能被后端内嵌。产物路径由 `.gitignore` 忽略，不入库。

### 3.1 构建完整前端并接入后端

在仓库根目录下，先在 `front/` 中安装依赖并构建，再把产物拷贝到 embed 目录：

```powershell
cd front
pnpm install --frozen-lockfile
pnpm build            # 成功后再同步产物
cd ..
if ($LASTEXITCODE -ne 0 -or !(Test-Path front/dist/index.html)) { throw '前端构建失败' }
New-Item -ItemType Directory -Force -Path src/service/dist | Out-Null
Copy-Item front/dist/* src/service/dist/ -Recurse -Force
```

在干净构建目录同步，避免混入旧静态文件。Linux/macOS 可执行 `mkdir -p src/service/dist && cp -R front/dist/. src/service/dist/`。Docker 前端由独立容器提供，见[部署指南](DEPLOY_DOCKER.md)。

### 3.2 仅开发后端（最小占位）

无前端产物时，为让 `go build` 通过，可放入最小占位文件（见下方命令）。此时页面为空壳，但 HTTP API / 路由 / JWT 等后端逻辑可正常开发与自测。

```powershell
New-Item -ItemType Directory -Force -Path src/service/dist | Out-Null
if (Test-Path src/service/dist/index.html) { throw '已有页面，无需写入占位文件' }
@'
<!DOCTYPE html><html><head><title>Yearning</title></head><body><div id="app"></div></body></html>
'@ | Set-Content -Encoding UTF8 src/service/dist/index.html
```

> Linux/macOS 直接用仓库自带脚本（已存在的文件不会被覆盖，可安全重复执行）：
>
> ```bash
> ./scripts/prepare-embed.sh
> ```
>
> 干净 clone 后 `go build ./...` 报 `no matching files found`，就是缺这一步。

---

## 4. 安装依赖

主程序和引擎是两个模块。以下命令从根目录运行，不修改全局代理或重写依赖声明：

```powershell
go mod download
Push-Location engine
try { go mod download } finally { Pop-Location }
```

前端依赖在 `front/` 下执行 `pnpm install --frozen-lockfile`。若网络受限，按团队要求设置当前会话的代理或镜像。仅在主动调整依赖时更新锁文件。

---

## 5. 编译校验（可选但推荐）

```powershell
go build ./...
go vet ./...
Push-Location engine
try {
    go build ./...
    go vet ./...
} finally { Pop-Location }
```

> 纯语法级检查可用 `gofmt -e -l ./src ./cmd`。

### 5.1 单元测试

```bash
go test ./...   # 在仓库根运行，覆盖主程序及工具；含 archguard 契约测试
(cd engine && go test ./...)   # 根目录的 ./... 不包含独立引擎模块
```

HBase 网关默认关闭。[安全网关](../engine/hbase-gateway/README.md)使用 Java 11 和 HBase 2.5.11。[接入指南](engine-refactor/hbase-datasource-design.md)列出回环与隔离实机测试，生成客户端见[绑定说明](../engine/internal/hbasethrift/README.md)。

`engine/api.EngineDescriptor` 和 `src/model` 的工单状态常量是前端契约来源。在仓库根目录执行 `go generate ./tools/contracts` 更新 `front/src/types/contracts.generated.ts`，再执行 `go test ./tools/contracts ./src/archguard`。原有 `@/apis/engines`、`@/types` 导出路径不变。不要手改生成文件。

以下集成用例需要隔离、可写的 MySQL。归档测试的变量拼写为 `YEARING_TEST_META_DSN`，锁测试也接受该变量。未配置时会跳过，跳过不代表通过：

```bash
YEARING_TEST_META_DSN="$ISOLATED_META_DSN" \
  go test ./src/service/ -run 'TestArchiveOnce|TestAcquireInstanceLock' -count=1
```

---

## 6. 初始化数据库

仅首次安装到空的平台库时执行，创建表和初始账号。已有平台库先备份元数据和 `SecretKey`，正常启动时由持锁实例执行 `UpdateData`。迁移失败先排查日志及结构冲突，不要重复初始化或例行运行 `migrate`。例如旧任务的 `base` 与 `data_base` 均有值且不一致时，应先在备份副本核对冲突，不能直接覆盖目标值。

```powershell
go run . install -c conf.toml
```

默认账号：`admin` / `Yearning_admin`（登录后请立即修改）。

---

## 7. 启动开发服务

```powershell
go run . run -c conf.toml -p 8000
```

- 访问 `http://127.0.0.1:8000`（有前端产物时打开完整 UI）。
- 主实例就绪后检查 `/health` 和 `/metrics`；二者不作为备用实例的存活探针，见[可观测性](OBSERVABILITY.md)。
- 默认只允许一个主程序；竞争 MySQL 命名锁失败即退出。所有副本设置 `YEARNING_STANDBY=true` 后，备用实例等待接管，不处理业务请求或执行迁移。`/livez` 为存活探针，`/readyz` 仅在主实例升级、配置加载和工单对账完成后返回 200。启动成功日志为 `primary ready`；等待锁时为 `waiting for primary lock`。
- `SIGTERM` 或 Ctrl+C 触发排空。当前主实例退出时不要自动重放未确认的变更。部署约束及接管流程见 [Kubernetes 指南第 5.1 节](DEPLOY_K8S.md#51-可选单主多备自动接管)。

---

## 8. 数据引擎

主程序以 HTTP + JSON 调用独立引擎。`conf.toml.template` 的 `RpcAddr` 为 `127.0.0.1:50001`，引擎默认监听 `:13307`。以下本地示例要求将 `RpcAddr` 改为 `127.0.0.1:13307`。

所有业务源（含 MongoDB、Redis）的实际查询均由引擎 `/v1/read` 完成；`/v1/query` 只做预检。元数据、审核、执行与在线 DDL 的接口见[调用契约](../src/lib/dbengine/design.md)。

### 8.1 编译并启动引擎

```powershell
cd engine
go build -o ../bin/engine.exe ./cmd/engine
if ($LASTEXITCODE -eq 0) { ../bin/engine.exe -addr 127.0.0.1:13307 }
```

常用启动参数：

| 参数 | 说明 |
|---|---|
| `-addr :13307` | HTTP 监听地址 |
| `-auth-token <token>` / 环境变量 `ENGINE_AUTH_TOKEN` | 共享访问令牌：非空时业务方法要求 `authorization: Bearer <token>`（/healthz 豁免）。主程序侧配 `[General].RpcToken` 同值即启用 |
| `-tls-cert` / `-tls-key` / `-tls-client-ca` | TLS / mTLS（证书一键生成：`engine/scripts/gen-tls-certs.sh`；详见 `engine/README.md`） |
| `-metrics-addr :13308` | 独立 Prometheus /metrics HTTP 口（空 = 关闭） |

### 8.2 隔离数据源联调

MySQL / PostgreSQL 审核需要真实数据源：数据库负责语法与执行计划校验，项目负责审核策略，审核不执行待审变更。高危操作还需 [DBA 特批](engine-refactor/dba-approval.md)，普通规则继续按审核级别处理。

在隔离网络准备测试库、最小权限查询账号和变更账号。填写数据源地址时从**引擎进程**判断可达性。容器里的 `127.0.0.1` 指容器本身，不是主程序或宿主机；使用同网络服务名或引擎可访问的受控转发，并确认副本集、集群返回的节点地址同样可达。分别验证连接、目录权限和只读查询；连接成功不能证明变更权限。

可复用环境：[数据源 Compose](../docker/source-validation/README.md)、[Doris 开发实例](../docker/doris/README.md)、[拓扑切换](../docker/topology-validation/README.md)、[执行中断](../docker/execution-validation/README.md)。不要复用生产源、共享账号或在文档中保存环境凭据。

---

## 9. CLI 命令速查

```text
Yearning install        # 初始化数据库并建初始账号
Yearning run            # 启动服务（-p 端口）
Yearning migrate        # 仅特定旧结构的破坏性修复，不用于例行升级
Yearning reset_super    # 重置 admin 密码
Yearning version        # 显示版本
Yearning run -h         # 查看运行参数
```

---

## 10. 常见问题

| 现象 | 原因与解决 |
|---|---|
| `go build` 报 `no matching files found` | 前端 embed 产物缺失，见第 3 节在 `src/service/dist/` 放入产物或使用最小占位 |
| 进程秒退，日志含 `SecretKey 强度不足或仍是模板示例值` | `conf.toml` 的 SecretKey 仍是占位值，替换为随机串（第 2 节） |
| 第二个实例因锁冲突退出 | 同一 MySQL 服务端的命名锁跨库共享。排查重复进程；需要备机时按部署指南统一配置，不能关闭互斥 |
| SQL 检测/执行报 `Unauthenticated` 或连接拒绝 | 引擎启用了 `-auth-token` 而主程序 `RpcToken` 未配同值（或反之）；两端对齐后重启主程序 |
| 下载依赖超时 | 检查当前网络、代理、模块镜像及工具链版本 |
| 页面空白 | 使用了第 3.2 节的占位产物；接上真实前端构建产物即可 |
| 升级前端依赖后 dev 页面黑屏 | Vite 依赖预构建缓存陈旧：`rm -rf front/node_modules/.vite` 后重启 dev server |
| 端口被占用 | `run` 命令加 `-p <端口>` |
| 修改配置文件后需重启 | 配置在启动时读取，改动后重启进程 |

---

## 11. 隔离环境功能测试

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

### 11.1 变更提单审核边界

在仓库根目录运行 `TestChangeSubmissionAudit` 可离线验证五种数据源的单笔、批量，以及 SQL 助手入口的审核阻断、规则读取失败、warning、DBA 特批和工单类型边界；另覆盖批量后项失败时整批不落库，以及不可执行示例 SQL。该套件使用 HTTP 引擎替身验证主程序边界，不代替各数据源的真实规则和执行验收。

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

---

### 11.2 故障重验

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

### 11.3 Redis 与 MongoDB 隔离集成测试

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

## 12. 历史编号维护工具

以下工具不是安装或升级步骤。只在存在相应旧编号时评估使用。先停止所有写入并备份，检查当前版本新增的关联表、外部引用和执行证据，在隔离副本上预演并逐项核对。两者默认只预演，`-apply` 才会写库，不能假定覆盖所有下游引用。

在仓库根目录运行（Bash）：

```bash
go run ./tools/shorten-source-id -meta-dsn "$ISOLATED_META_DSN"
go run ./tools/renumber-orders -meta-dsn "$ISOLATED_META_DSN"
```

- [数据源 ID 工具](../tools/shorten-source-id)：处理旧 UUID。核对工单、自动任务的 `source_id` 和权限组中的 DDL、DML、查询授权。新建数据源由 `factory.NextSourceId()` 分配短 ID。
- [工单编号工具](../tools/renumber-orders)：处理旧随机编号。核对工单、批次、查询记录、回滚、流程、评论和外部链接。

## 13. 工单编号规则

SQL 工单与查询工单以自增 `id` 为编号基础：

- **普通工单**：`work_id` = 该行的自增 `id`（如 `144`）。做法是先落库拿到 id，再回填 `work_id`。
- **项目级工单**：项目号 = 项目内**首条子工单**的自增 id；各子工单编号为 `项目号-1`、`项目号-2`…
  （按提交顺序），并共享 `batch_id` = 项目号。
- 生成入口统一为 `factory.OrderNo(id, seq)`：`seq=0` 为普通工单/项目号，`seq>0` 追加 `-序号`。
- **列表里的顺序**：列表本身按「待审批优先 + 时间」排序，会把同一项目的子工单打散（-2 排到 -1 前）。
  因此 `common.GroupedOrderPage` 出来后会做一次 `groupBatchRows`：把同一批次收拢到该批次首次出现的
  位置并按 id 升序排列，保证展开后严格是 -1、-2、-3…（普通工单位置与排序不变）。
- 编号搜索按「精确命中 or 该项目全部子工单」（`common.AccordingToWorkId`）；数字编号用子串
  匹配会命中大量无关工单（搜 `1` 命中所有含 1 的编号）。
