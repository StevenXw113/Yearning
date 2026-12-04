# Yearning 4.0 开发与接口

状态：开发阶段，2026-12-04。对应 issue #1273 的流程与权限第一阶段，约束和后续范围见 [阶段计划](PLAN.md)。

## 入口与模型

`front/` 已直接替换为 React 19 + TypeScript + Tailwind CSS v4，使用基于 Radix 的 shadcn/ui 组件；访问 `/` 或 `/front/`。支持明暗主题、Ctrl+K / ⌘K、流程编排、角色分配、账号、数据源和审核规则管理。删除旧 Vue 与 `/api/v2` 路由及旧 HTTP 处理代码，只提供 `/api/v4/*` 业务接口。

元数据库固定为 **MySQL 8 / utf8mb4**，启动时校验版本；Docker 沿用 `mysql:8.0`，不升级数据库引擎，不迁往 PostgreSQL。业务数据源仍可使用引擎支持的 MySQL、PostgreSQL、MongoDB、Redis、Doris；这与元数据库的选择无关。

| 概念 | 作用 |
| --- | --- |
| `CoreAccount.role` | `admin` 管理模板、账号、角色、源和规则；`member` 查看参与的流程 |
| `members` | 可以提交申请的用户，管理员也必须显式加入 |
| `change_review` | 1..N 个有序数据源阶段，每阶段 1..10 级审批和独立执行人 |
| `query_access` | 一个可查询数据源阶段，审批访问资格，无 SQL 执行步骤 |
| 冻结快照 | 规则、参与人、目标身份指纹和 SQL 摘要，后续模板编辑不改变它 |
| 运行状态 | 阶段、审批位置、版本及执行占用；状态与事件记录同事务提交 |
| 查询 Grant | 有有效期的访问资格，绑定用户、数据源、数据库和源身份 |

同级任一审批人通过推进当前步，任一人拒绝终止整单。变更阶段末步通过只进入 `stage_execution_pending`。执行占用和完成服务只供可信执行适配器调用，没有浏览器可直接调用的“执行成功”接口。结果未知进入 `result_unknown`，不能直接重放。管理角色不授予业务越权能力。

保存、归档、审批携带 `version`，冲突返回 HTTP 409。归档清理当前成员索引，保留冻结参与人和历史。删除账号、源及规则前检查引用，不能删除冻结身份或修改活动记录的目标。

## 本地开发与打包

仓库根目录，PowerShell；Node.js >= 22.12，Go >= 1.27，元数据库 MySQL 8。

```powershell
Set-Location front
npm ci
npm run dev
```

Vite 地址以 `front/vite.config.ts` 为准，将 `/api` 代理到 `http://127.0.0.1:8000`。密码登录、MFA 二次登录及 OIDC 均使用新版认证路径。OIDC 回调需配置为 `https://<域名>/api/v4/auth/oidc/callback`。

嵌入单份 React 产物后编译 Go：

```powershell
# 从仓库根目录开始
Set-Location front
npm ci
npm run build
Set-Location ..
node scripts/embed-frontend.mjs
go build -o bin/Yearning.exe .
```

脚本替换 `src/service/dist/`，清除旧产物；Go 编译时嵌入此目录。前后端分开部署时，`docker/frontend.Dockerfile` 仅构建 React，Nginx 同源代理新版 API。

首次安装使用 `Yearning install`；已初始化的 MySQL 8 直接 `Yearning run`。配置见 [开发指南](../DEVELOPMENT.md)。启动仅维护账号、数据源、配置、审核规则四类基础表及新版治理表，不再创建旧权限组、工作流、工单或归档表。现有历史表及数据保留，旧工单不会由新版本继续调度执行。

## 角色初始化与数据边界

显式角色只引导一次：已有 `admin` 与首次引导时 `SuperUsers` 中名称完全一致的账号获得管理角色，其他用户为 `member`。后续撤销角色不会因重启重新授予；不能降级最后一个管理员。新建账号始终为 `member`，角色变更走单独接口。首次引导找不到管理员时拒绝启动；账号增加唯一索引，旧库若存在重复身份须先人工处理。

数据源不再绑定流程和规则；流程阶段指定源和规则。旧权限组不自动转成流程成员。新增源口令使用 AES-GCM，加密列扩容到 1024；响应仅返回是否配置口令，审核事件不保存口令或 TLS 私钥。账号响应不包含口令、哈希或 MFA 密钥。

本次开发未连接真实元数据库执行初始化或 DDL；这些操作在部署启动时发生。切换后旧 API 调用方需要同步使用新契约。

## API

业务接口使用 Bearer JWT，角色每次读取数据库；成功响应为 `{code:1200,payload:...,text:""}`。已知错误使用对应 HTTP 状态，内部数据库错误不返回 SQL 或凭据。JSON 请求拒绝未知顶层字段及多个对象，大小最多 5 MiB。

| 方法 | 路径（相对 `/api/v4`） | 含义 |
| --- | --- | --- |
| POST | `/auth/login`、`/auth/mfa` | 密码登录、MFA 二次登录 |
| GET | `/auth/oidc/state`、`/auth/oidc/callback` | SSO 授权地址及回调 |
| GET | `/auth/mfa/status` | 当前账号 MFA 状态 |
| POST | `/auth/mfa/setup`、`/auth/mfa/enable`、`/auth/mfa/disable` | 自助配置 MFA |
| GET | `/me` | 当前身份和管理角色 |
| GET | `/options` | 安全的用户、数据源和规则选择项，仅管理员 |
| GET / POST | `/flows` | 可见流程列表 / 新建模板 |
| GET / PUT / DELETE | `/flows/:id` | 查看 / 编辑 / 归档，DELETE 查询串带 `version` |
| GET / POST | `/users` | 账号列表 / 创建，管理角色必需 |
| PUT / DELETE | `/users/:username` | 更新资料和密码 / 删除账号 |
| PUT | `/users/:username/role` | `{role:"admin"或"member"}` |
| GET / POST | `/sources` | 数据源列表 / 创建 |
| PUT / DELETE | `/sources/:source_id` | 修改 / 删除数据源 |
| GET / POST | `/rules` | 规则列表 / 创建 |
| PUT / DELETE | `/rules/:id` | 修改 / 删除规则 |
| GET / POST | `/runs` | 冻结参与人的最近 200 条记录 / 提交冻结申请 |
| GET | `/runs/:id` | `{run,snapshot,events}`，仅冻结参与人 |
| POST | `/runs/:id/decisions` | `{version,action:"approve"或"reject",reason}` |

流程定义：

```json
{
  "id": 0, "version": 0, "name": "生产变更", "description": "",
  "kind": "change_review", "enabled": true, "members": ["developer"],
  "stages": [{
    "name": "生产主库", "source_id": "<source-id>", "database": "app",
    "rule_id": 1,
    "approval_steps": [{"name": "DBA 审批", "approvers": ["reviewer"]}],
    "executors": ["operator"]
  }]
}
```

`query_access` 只有一个阶段，执行人为空。提交冻结申请：`{flow_id,flow_version,sql,purpose,grant_duration_minutes?}`。变更 SQL 非空、最多 4 MiB，数据库只存摘要；查询申请 SQL 必须为空，授权 5–1440 分钟，默认 60 分钟。状态中的阶段和审批索引从 0 开始，拒绝理由必填。

**冻结接口只完成模型冻结，不等同 SQL 预检通过或可直接执行的工单。** 完整预检、SQL 安全保管、工单与审批界面、执行适配器及 Grant 查询会话仍待接入。旧 SQL 查询和执行接口已删除，当前工作台不提供替代执行入口。

## 验证记录

2026-12-04，本次工作区验证结果：

- `front/` 执行 `npm run build` 通过，包含 `tsc --noEmit` 和 Vite 生产构建。
- `node scripts/embed-frontend.mjs` 成功替换单份嵌入产物。
- `go build -o bin/Yearning-v4.exe .` 和 `go build ./src/...` 通过。
- `git diff --check` 通过。静态复审修复 MySQL 引用检查的事务快照竞态、冻结目标身份检查、归档成员索引及最后管理员保护。
- `go build ./...` 曾因工作区已有 `tmp_probe/local-development` 不可访问而无法枚举，改用上述主程序及 `src` 范围编译；未删除该已有目录。

上述编译阶段未新增或运行测试，未执行真实 MySQL 8 初始化、并发操作、业务 SQL 或浏览器联调；编译通过不代表运行时验收。随后完成了既有 MySQL 8 元库上的本地部署与 HTTP 检查，范围和结果见 [本地部署记录](local-deployment-2026-12-04.md)。
