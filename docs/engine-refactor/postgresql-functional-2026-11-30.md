# PostgreSQL 数据源重新接入与功能验证

> 状态：验收记录（仅适用于本次代码与环境）。当前行为与后续证据见[专题索引](README.md)；本文中的待办、进程和部署状态保留当时语义。

日期：2026-11-30。首页及批量工单已有修改先提交为 `fefe0c0` 并推送至 `origin/dev`。本次 PostgreSQL 重构参考 MongoDB、Redis 的独立配置、连接入口及引擎适配方式。

## 连接契约

```json
{
  "db_type": 1,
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

- `database` 必须填写真实 PostgreSQL database；查询和工单中的“库”选择仍表示 schema。
- PostgreSQL 不读取旧 `ip/port`，不再回退到 `postgres` 或同名用户库。旧数据源需要编辑补全连接配置。
- `address` 只接受主机名或 IP；端口、数据库、用户名和口令分别配置。凭据、URI、连接关键字注入及混用其他引擎命名空间会被拒绝。
- `ssl_mode` 显式选择 `disable`、`require` 或 `verify-full`。`require` 仅加密，`verify-full` 校验证书及主机名；CA、客户端证书与私钥沿用现有独立字段。
- 新增和编辑界面提供连接数据库、TLS 模式及旧配置补填提示。列表按 `connection.postgres.address` 展示和搜索，列表不返回口令或证书材料；编辑不触碰的凭据及 TLS 字段继续保留。

## 代码组织与行为

- `engine/api/connection.go` 定义严格的 PostgreSQL 配置命名空间。
- `engine/postgresconn` 为应用与引擎共享的 pgx 连接入口，统一数据库、凭据、schema、TLS、连接超时和连接池设置。
- `src/model/postgresql_connection.go` 负责口令解密及应用连接生命周期；`src/lib/dbengine/postgresql.go` 负责 schema、表、字段、索引、补全和结构摘要。
- `engine/internal/server/exec_postgresql.go` 使用同一连接契约；请求不会关闭由引擎缓存持有的连接池。
- SQL 审核继续调用真实 PostgreSQL Parse/Describe 和不带 ANALYZE 的 EXPLAIN，审核策略由项目自身实现。审核不执行待审 DDL/DML。
- 查询使用只读事务、事务内 `SET LOCAL search_path` 和 30 秒查询超时，阻止通过函数间接修改业务数据。
- 删除固定数据库、手工拼接 PostgreSQL DSN 和重复元数据查询路径。PostgreSQL 的 schema/table 元数据接口增加与 Redis 相同的数据源权限检查。

## 验证结果

| 范围 | 结果 |
| --- | --- |
| 引擎全量 `go test -mod=readonly ./...` | 17 个包通过，291 个顶层测试通过；含子测试 749 项通过，3 项跳过 |
| 应用全量 `go test -mod=readonly ./...` | 21 个包通过，175 个顶层测试通过；含子测试 554 项通过，8 项跳过 |
| 最终变更包回归 | model、dbengine、manage/db、fetch、PostgreSQL 元数据权限与共享连接测试通过 |
| 前端全量 Vitest | 21 个测试文件，139 项通过 |
| 前端数据源专项 | 34 项通过，包含 PostgreSQL 创建、编辑、旧配置补填及 MongoDB/Redis 回归 |
| 类型检查与生产构建 | `vue-tsc --noEmit`、`pnpm build` 通过 |
| 变更文件 ESLint | 0 错误，2 项既有的解构变量未使用警告 |
| 真实 PostgreSQL 功能测试 | 最终 47 项全部通过；前两轮各 45 项全部通过 |
| 主应用兼容性 | 8000 端口健康、现有账号正常登录及有权限的数据源接口通过；主元库 9 条连接配置兼容当前部署版本 |

全量 Go 回归显式启用了真实本地 MySQL、PostgreSQL 和 Redis 测试源。部分 MongoDB、归档、锁及另有专用环境要求的测试跳过；PostgreSQL 功能测试在独立应用上单独执行。没有将跳过项计入通过项。

真实 PostgreSQL 验证通过产品路由、HTTP 认证、WebSocket msgpack 协议及直接数据核对完成，覆盖：

- SCRAM 认证、特殊字符口令、与登录角色不同的业务数据库；三种 TLS 模式；错误口令、未知数据库、未受信证书、旧配置拒绝。
- 数据源创建、加密落库、编辑保留口令与 TLS、探活、按新地址搜索及响应脱密。
- schema、表、字段、复合索引、补全；系统及排除 schema 过滤；无权账号拒绝。
- 原生语法和对象校验、WHERE 规则、审核不执行 DDL 或修改业务行。
- 提交者不可自批、审批等待、真实提交执行、防重复写入、记录落库、失败事务整体回滚及实际 DDL 执行。
- 查询申请审批、三行结果预算、敏感列脱敏、schema 切换隔离、直接写入及函数间接写入拒绝、查询审计落库。

主应用管理列表没有使用管理员身份直接验证：现有测试账号没有该权限。主应用兼容性通过该账号有权访问的接口与只读元数据检查完成；新测试应用的管理列表包含在真实功能测试中。

## 保留的测试环境

| 服务 | 地址或位置 |
| --- | --- |
| PostgreSQL 17.4（SCRAM、TLS） | `127.0.0.1:15434` |
| 新测试引擎 | `127.0.0.1:23310` |
| 新测试应用 | `http://127.0.0.1:18004` |
| 独立元数据库 | `127.0.0.1:13308/yearning_pg_ft_20261130` |
| 配置、凭据、日志、PID、备份 | `.tmpgotest/postgres-refactor/`（Git 忽略目录） |

三轮业务数据库均保留：`ftp_db_18ecd81b3817e34c`、`ftp_db_18ecd8a92bdfa964`、`ftp_db_18ecd970a279227c`。最终数据源 ID 为 `5gvW`，schema 为 `audit`；最终开发、审批、无权账号名称分别保存在 `state-18ecd970a279227c.json` 中，口令仍使用此前授权的本地测试凭据文件。

首轮测试曾复用主元库，随后完整备份并克隆到上述独立元库。首轮新数据源配置记录已从主元库迁移至独立元库，避免旧主程序严格 JSON 解码不认识 `postgres` 字段；源配置、账户、工单、执行记录和业务数据均保留在克隆及备份中。后两轮全部使用独立元库。测试入口检查本地元库名称、端口及专用引擎地址，配置不隔离时拒绝执行。

此前 MongoDB、Redis、MySQL、PostgreSQL 测试实例和数据继续保留。本轮只重启过新建的 18004 测试应用以切换元库，主应用及既有测试服务未切换版本。

在仓库根目录复测：

```powershell
$env:YEARNING_POSTGRES_TEST_URL='http://127.0.0.1:18004'
$env:YEARNING_POSTGRES_TEST_ROOT='C:/hub/Yearning/.tmpgotest/postgres-refactor'
go test -mod=readonly ./src/handler/personal -run '^TestPostgreSQLFunctionalLive$' -count=1 -v
```

每次复测创建并保留独立业务数据库和账户。已有环境可通过忽略目录中的 `start-postgres.ps1`、`start-app.ps1` 恢复；不需要重新初始化数据目录。测试元库依赖此前保留的本机 13308 MySQL 实例。报告不包含凭据。

## 部署边界

本次 PostgreSQL 重构运行于 18004/23310 的测试应用与引擎，尚未替换 8000/13307 的主应用。部署时需同步更新应用、引擎和前端，并在管理界面补全旧 PostgreSQL 数据源的真实 database 与 TLS 配置。

PostgreSQL 尚不提供自动前镜像回滚；失败事务的数据库回滚已经实测。元数据接口沿用项目现有标识符限制，含空格或特殊引号的 schema/table 名称不属于本次覆盖范围。本轮实际数据库验证基于 PostgreSQL 17.4。
