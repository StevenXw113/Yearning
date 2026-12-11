# 开发数据源与隧道维护

状态：开发环境专用运维说明。更新日期：2026-12-10。目标服务器：146.56.205.86。本文维护数据源登记与隧道步骤，验证缺口统一见[待验证清单](PENDING_VALIDATION.md)。

以下为更新日期时的 9 个开发配置，覆盖五种源、Redis 单机/集群、PostgreSQL 主备；连接状态以实际探活为准。平台元数据库保持 MySQL；主程序和引擎部署配置位于忽略目录 `.runtime/engine-ownership/`。

| 数据源 | source_id | 模式 | 本地隧道端口 |
| --- | --- | --- | --- |
| MySQL | 7ea1b974 | 读写 | 13306 |
| MongoDB | 7ddf6b63 | 读写 | 27317 |
| Redis standalone | dfd998b6 | 读写 | 16379 |
| Redis Cluster | a65695f0 | 读写 | 17001–17006 |
| PostgreSQL change | 2bd29f36 | 变更 | 15432 |
| PostgreSQL query | 5d6c9540 | 查询 | 15432 |
| PostgreSQL standby | 1e39f2d5 | 查询 | 25433 → 远端 15433 |
| Doris change | bab1fc38 | 变更 | 19030 |
| Doris query | 2efb2b93 | 查询 | 19030 |

数据源使用 `Remote development` 环境、`test` 标签，负责人为 `admin`。审批流程保留提交、管理员审核和执行环节。新增用户仍需显式授权。

## SSH 隧道

隧道脚本及 DPAPI 加密口令保留在受 ACL 保护的 `.cache/server-sources/`，不写入 Git。Python 依赖及 known_hosts 位于 `.runtime/engine-ownership/ssh/`。隧道进程需要保持运行并具备断线重连能力。

重启后可在当前管理员账号下执行：

```powershell
& .\.cache\server-sources\start-tunnels.ps1
```

未设置开机自启。Redis 集群总线端口不登记为独立数据源，Doris BE 也不登记为独立连接。

## 前端入口

开发服务监听 `0.0.0.0:5173`，接口及 WebSocket 通过 Vite 转到本机 8000。前端进程和日志见 `.cache/frontend-lan-runtime.json`、`.cache/frontend-lan.stdout.log`、`.cache/frontend-lan.stderr.log`。局域网可达性受网卡与防火墙配置影响，需要按实际环境核对。

```powershell
Set-Location C:\hub\Yearning\front
pnpm dev
```

数据源详情仍使用紧凑响应式表单，包含各源认证、部署模式、连接库和 TLS 配置。密码留空沿用已保存值。
