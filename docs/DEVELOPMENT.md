# 本地开发指南（Yearning 4.0）

状态：`v4.0` 分支现行指南，2026-12-04。流程、接口契约和当前未完成范围见 [4.0 说明](v4/README.md)。

## 环境与目录

| 依赖 | 要求 |
| --- | --- |
| Go | >= 1.27，主应用与 `engine/` 分别为 Go module |
| 元数据库 | MySQL 8，utf8mb4；沿用现有版本，不迁往 PostgreSQL |
| Node.js | >= 22.12，使用 npm 与 `front/package-lock.json` |
| 审核引擎 | `engine/` 源码构建的独立进程 |

`front/` 为唯一 React 前端，`src/` 为 Go 后端。业务 API 仅 `/api/v4/*`，健康探针 `/health`、指标 `/metrics`。原 Vue、v2 HTTP 处理代码及旧工单后台调度已移除。

## 配置和初始化

仓库根目录，PowerShell：

```powershell
Copy-Item conf.toml.template conf.toml
```

配置 `[Mysql]` 连接现有 MySQL 8；设置随机 `[General].SecretKey`（建议 32 字符以上，可由 `SECRET_KEY` 环境变量覆盖），将 `RpcAddr` 与引擎监听地址对齐。保持原主密钥才能解密现有数据源凭据。

首次安装，在仓库根目录执行：

```powershell
go build -o bin/Yearning.exe .
./bin/Yearning.exe install -c conf.toml
```

已有 MySQL 8 元数据库直接启动，**不要重复 install**。启动只维护当前账号、源、配置、规则和新版治理表，保留旧库历史表及数据；旧数据源权限组不转换为新流程权限。元库不是 MySQL 8 时拒绝启动。

默认账号 `admin / Yearning_admin`，登录后在账号管理中修改密码。`SuperUsers` 仅在第一次角色引导时使用，后续角色变更通过管理接口持久化，重启不重新授予。

OIDC 启用后，身份提供方与 `[Oidc].RedirectUrL` 统一配置为 `https://<域名>/api/v4/auth/oidc/callback`。密码与 MFA 登录路径也在 `/api/v4/auth` 下。

## 前端与 Go 构建

仓库根目录，PowerShell 或 POSIX shell（`Set-Location` 在 POSIX shell 中用 `cd`）：

```powershell
Set-Location front
npm ci
npm run build
Set-Location ..
node scripts/embed-frontend.mjs
go build -o bin/Yearning.exe .
```

`npm run build` 包含 TypeScript 检查。嵌入脚本替换 `src/service/dist/`，Go 通过 `go:embed` 内嵌该目录，因此每次更新前端后必须重新编译 Go。访问 `/` 或 `/front/`。

前端开发，在 `front/` 执行 `npm run dev`，访问 `http://127.0.0.1:5174/front/`，`/api` 代理到本地 8000 端口。仅开发 API 时可用 `scripts/prepare-embed.sh` 创建占位页；存在真实产物时不会覆盖。

启动后端，仓库根目录：

```powershell
./bin/Yearning.exe run -c conf.toml -p 8000
```

## 引擎与 Docker

`engine/` 为独立 Go module，主程序通过 `replace engine => ./engine` 引用共享契约。引擎能力、规则及命令见 [引擎说明](../engine/README.md)。4.0 当前先实现冻结审批模型和管理页面，真实执行与 Grant 查询会话尚未接入；引擎可用不等于新版工单已经可以执行。

Docker：从 `docker/` 目录复制 `.env.example` 为 `.env` 并配置后，执行：

```sh
docker compose build
# 仅首次空库安装执行下一行
docker compose run --rm yearning /opt/Yearning install
docker compose up -d
```

Compose 元数据库仍为 `mysql:8.0`，不要更换镜像主版本或复用其他版本数据目录。前端镜像只编译单份 React，后端纯 API 镜像嵌入占位页，统一由 Nginx 提供页面和同源 API。

## 验证和历史资料

按本次会话约束，未获用户请求不新增或运行测试；可以执行格式化、类型检查和编译。真实 MySQL 初始化、并发授权、执行及浏览器操作需要对应环境验证，不能以编译通过替代。

`docs/engine-refactor/` 内历史验收只对应当时代码与环境。旧版部署和用户指南保留为历史资料，4.0 当前入口与范围以本指南及 [4.0 说明](v4/README.md) 为准。
