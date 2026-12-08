# 服务器数据源登记与验收记录

日期：2026-12-08。目标服务器：146.56.205.86。

已登记并保留 9 个数据源，覆盖 MySQL、MongoDB、Redis 单机与集群、PostgreSQL 主备、Doris FE。PostgreSQL 主库与 Doris 分别登记查询和变更账号。9 个数据源的连接测试与元数据接口均通过；列表已确认仍保留全部 9 条。

| 数据源 | source_id | 访问模式 | 本地隧道端口 | 连接 / 元数据 |
| --- | --- | --- | --- | --- |
| Remote MySQL 146.56.205.86 | 7ea1b974 | 读写 | 13306 | 通过 / 通过 |
| Remote MongoDB 146.56.205.86 | 7ddf6b63 | 读写 | 27317 | 通过 / 通过 |
| Remote Redis standalone 146.56.205.86 | dfd998b6 | 读写 | 16379 | 通过 / 通过 |
| Remote Redis Cluster 146.56.205.86 | a65695f0 | 读写 | 17001–17006 | 通过 / 通过 |
| Remote PostgreSQL change 146.56.205.86 | 2bd29f36 | 变更 | 15432 | 通过 / 通过 |
| Remote PostgreSQL query 146.56.205.86 | 5d6c9540 | 查询 | 15432 | 通过 / 通过 |
| Remote PostgreSQL standby 146.56.205.86 | 1e39f2d5 | 查询 | 25433 → 远端 15433 | 通过 / 通过 |
| Remote Doris change 146.56.205.86 | bab1fc38 | 变更 | 19030 | 通过 / 通过 |
| Remote Doris query 146.56.205.86 | 2efb2b93 | 查询 | 19030 | 通过 / 通过 |

## 保留与访问范围

- 环境为 `Remote development`，环境标签为 `test`，负责人为 `admin`。
- 使用管理员专用登记方式；登记前后所有权限组内容完全一致，没有自动向普通用户授予查询或变更权限。
- 审批流程为 `Remote server test approval`，保留管理员审核与执行环节。
- 本轮没有创建正式业务工单或执行业务写入。
- 本地 Yearning 元数据库配置沿用原开发库。

## 元数据检查范围

- MySQL：可见 23 个库；检查 `native_audit.native_probe` 的字段目录，共 2 列。
- MongoDB：检查 `yearning_dev` 的集合目录，不采样业务文档。
- Redis：单机可列出 16 个逻辑库，集群使用 `db0`；键目录返回受平台 200 条上限约束，不能视为全量键数。
- PostgreSQL：主库查询、主库变更、备库均能列出 schema，并读取 `app.connection_checks` 的字段目录，共 2 列。
- Doris：检查 `yearning_doris_dev.connection_checks` 的字段目录，共 2 列。
- 以上覆盖连接与元数据能力；数据库 AI 助手当前仅支持 MySQL，不能据此宣称其他引擎的助手生成与优化已通过。

## SSH 隧道维护

本地连接通过 SSH 隧道访问服务器回环端口。隧道脚本和状态保留在受 ACL 保护的 `.cache/server-sources/` 目录；SSH 口令以 Windows DPAPI 加密保存，不写入本文或 Git。

隧道保持运行并支持断线重连。系统重启后，可在当前管理员账号下手动启动：

```powershell
& .\.cache\server-sources\start-tunnels.ps1
```

未设置开机自启。PostgreSQL 备库使用本地 25433，避免占用原有的 15433 服务。Redis 的 27001–27006 为集群总线端口，不登记为额外数据源；Doris BE 不作为独立数据源登记。

## 数据源详情界面

`front/src/views/manager/db/dbModal.vue` 已按参考图改成宽 680px 的紧凑弹窗，桌面双列、窄屏单列，表单独立滚动，底部固定测试连接、取消、保存。审批步骤和高级配置默认折叠；保留 MongoDB 认证库、Redis 模式、PostgreSQL 连接数据库与 TLS 设置。密码留空沿用保存值。

验证：`pnpm build` 通过（包含 TypeScript 类型检查）；浏览器检查了 MySQL、PostgreSQL、Redis Cluster、MongoDB 详情字段、折叠面板、取消操作，以及桌面和窄屏布局。检查过程中没有保存数据源配置。

## 局域网开发入口与工单申请图标

- 访问地址：`http://172.17.30.38:5173/front/`。
- Vite 配置固定监听 `0.0.0.0:5173`，端口占用时直接报错，接口继续代理到本机 8000。
- Windows 入站规则 `Yearning-Frontend-LAN-5173` 仅允许以太网网卡上、来自 `172.17.30.0/24` 的 TCP 5173 连接。该规则限定本机地址 `172.17.30.38`；地址变化后需同步调整规则与访问链接。
- WebSocket 连接统一使用当前页面的主机、端口及 HTTP/HTTPS 对应协议，开发环境也通过 Vite 代理，避免其他电脑误连自己的 `127.0.0.1:8000`。
- 工单申请的 MySQL、MongoDB、Redis、PostgreSQL、Doris 图标采用一致尺寸与底框，补齐 Doris 品牌标志；SVG 与许可均保存在项目内。
- 从本机通过局域网地址验证首页返回 200、登录成功、接口代理保留身份校验、工单申请显示全部 9 个数据源，9 张卡片图标全部加载成功。尚未使用另一台局域网电脑复测。
- 前端类型检查与生产构建通过。当前运行入口保持为开发服务；未设置系统开机自启。

前端手动重启（后端与数据库隧道仍需保持运行）：

```powershell
Set-Location C:\hub\Yearning\front
pnpm dev
```

当前前端进程信息与日志分别保存在 `.cache/frontend-lan-runtime.json`、`.cache/frontend-lan.stdout.log`、`.cache/frontend-lan.stderr.log`。
