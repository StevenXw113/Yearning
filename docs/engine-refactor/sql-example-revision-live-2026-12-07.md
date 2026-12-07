# 示例 SQL 修订实库验收（2026-12-07）

验收通过：`TestSQLRevisionLive` 的 152 项检查全部成功，失败数为 0。测试耗时 6.31 秒，Go 包运行耗时 7.338 秒。逐项结果保存在 [JSON 证据](evidence/sql-revision-live-2026-12-07.json)，其中 `complete` 为 `true`。

## 环境和方式

| 组件 | 实际使用环境 |
| --- | --- |
| 元数据库及 MySQL 业务库 | MySQL 8.0.29，`127.0.0.1:13308` |
| PostgreSQL 业务库 | PostgreSQL 17.4，`127.0.0.1:15434`，TLS `require` |
| SQL 执行引擎 | 从当前 `engine/cmd/engine` 编译，临时监听 `127.0.0.1:23317` |
| 应用入口 | `httptest.NewServer` 加载当前 `router.AddRouter` 完整 HTTP 路由 |
| 测试代码 | `src/handler/order/audit/revision_live_test.go` |

HTTP 请求经过真实应用路由、权限检查、审批和执行逻辑，使用真实执行引擎和数据库，并直接查询业务表验证写入结果。每次运行创建独立元数据库、业务数据库、账号、权限和审批链。测试没有通过现有 8000 端口服务，也没有连接生产数据库。临时 HTTP 服务和本次启动的引擎已在结束后关闭。

PostgreSQL 验收规则启用了 `PostgresSyntaxValidation`、`PostgresObjectResolution`、`PostgresWritePredicate`。对象解析会生成最终审批需要的对象摘要。

## 验收结果

| 场景 | 已验证结果 |
| --- | --- |
| 示例提交与初始审批 | 客户端伪造的准备状态、版本、修订人被重置；强制人工执行；初始审批后不执行示例 SQL |
| 执行入口保护 | 未补充真实 SQL 时，执行、标记完成、重试、跳过及定时执行均被拒绝 |
| 修订权限与审核 | 要求 DBA 特批权限及对应数据源 DDL/DML 权限；拒绝越权查询历史、空说明、相同 SQL、非法列、缺少 WHERE、查询及跨类型 SQL |
| 保存与重新审批 | 保存本身不写业务数据；保留原稿和历史版本；清除旧审批及特批；从第一层重新审批；修订人不能终审 |
| 版本绑定 | 缺少版本或旧版本的审批、执行、标记完成和高危特批请求被拒绝；审批中再次修订会重置审批链 |
| 实际执行 | MySQL、PostgreSQL 审批后的当前 SQL 均真实写入；三个同时到达的执行请求只派发一次；执行记录携带修订号 |
| 执行失败 | 用主键冲突触发真实执行错误；工单记录失败状态和版本，原有业务行不变；失败后不能再修订已执行 SQL |
| 并发修订与平台外执行 | 两次同时修订只保存一个新版本；审批后在平台外真实执行，再标记完成成功 |
| 批量工单 | 混合批次在未准备的示例项前停止；修订并审批后，示例项与普通项按序实际执行 |
| 高危 DDL | DML 权限不能修订 DDL；新修订清除旧特批；普通终审不能替代特批；当前版本特批后实际执行 TRUNCATE |
| 归档 | 运行实际归档迁移后，归档详情和历史接口保留原稿、修订版本及执行记录；归档历史只读 |

## 保留的验收数据

本次元数据库为 `yearning_revision_20261207_101541_8cc3a7`，MySQL 和 PostgreSQL 业务数据库均为 `yr_revision_20261207_101541_8cc3a7`。保留这些独立数据库，以便复查工单、修订历史和执行后的业务数据。

| 工单号 | 用途 |
| --- | --- |
| `1`、`4` | MySQL、PostgreSQL 完整修订、执行及归档 |
| `2`、`5` | MySQL、PostgreSQL 真实执行失败 |
| `3`、`6` | MySQL、PostgreSQL 并发修订及平台外执行后标记完成 |
| `7-1`、`7-2` | MySQL 示例项与普通项混合批次 |
| `9` | MySQL 高危 DDL 修订及特批 |

## 复现

测试默认跳过；显式设置环境变量后才会创建并保留独立数据库。它依赖本机已有的专用验收配置 `.tmpgotest/postgres-refactor/conf.toml` 和凭据文件 `.tmpgotest/postgres-refactor/accounts.json`。测试校验本机数据库地址，使用配置中的 MySQL 凭据及 JSON 中的 `PostgresPassword`；报告不包含凭据。

在仓库根目录运行以下 PowerShell。运行前需要确认专用数据库已启动，且临时引擎端口 `23317` 空闲。每次运行都会保留新数据库，并覆盖指定的证据文件；需要保留多轮证据时应修改输出文件名。

```powershell
$env:GOCACHE = Join-Path $env:TEMP 'yearning-sql-revision-go-cache'
$env:YEARNING_SQL_REVISION_ROOT = (Get-Location).Path
$env:YEARNING_SQL_REVISION_EVIDENCE = Join-Path (Get-Location).Path 'docs/engine-refactor/evidence/sql-revision-live-2026-12-07.json'
$env:ENGINE_AUTH_TOKEN = [guid]::NewGuid().ToString('N')
$env:YEARNING_SQL_REVISION_ENGINE_TOKEN = $env:ENGINE_AUTH_TOKEN
$env:YEARNING_SQL_REVISION_ENGINE_URL = 'http://127.0.0.1:23317'
$sqlRevisionEngine = Join-Path $env:TEMP 'yearning-sql-revision-engine.exe'
Push-Location engine
try {
    go build -o $sqlRevisionEngine ./cmd/engine
    if ($LASTEXITCODE -ne 0) { throw 'Engine build failed' }
} finally {
    Pop-Location
}
$sqlRevisionProcess = Start-Process -FilePath $sqlRevisionEngine -ArgumentList @('-addr', '127.0.0.1:23317') -WindowStyle Hidden -RedirectStandardOutput (Join-Path $env:TEMP 'yearning-sql-revision-engine.stdout.log') -RedirectStandardError (Join-Path $env:TEMP 'yearning-sql-revision-engine.stderr.log') -PassThru
try {
    go test ./src/handler/order/audit -run '^TestSQLRevisionLive$' -count=1 -timeout=8m -v
    $sqlRevisionExit = $LASTEXITCODE
} finally {
    Stop-Process -Id $sqlRevisionProcess.Id -ErrorAction SilentlyContinue
}
if ($sqlRevisionExit -ne 0) { throw 'SQL revision live acceptance failed' }
```

## 验收边界

本次覆盖接口与真实数据库集成，没有进行浏览器交互验收、生产部署验收或长期负载测试。执行失败用例验证了单条 SQL 的约束冲突处理，没有验证多条 SQL 部分执行后的全部恢复路径。
