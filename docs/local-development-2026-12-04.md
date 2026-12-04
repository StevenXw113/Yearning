# 本地开发环境部署记录（2026-12-04）

本地运行当前源码构建的主应用、审核引擎和 Vite 开发服务。自建数据源及元数据库使用用户指定的 `146.56.205.86`，另接入用户指定的云 MongoDB。应用现已注册 5 个数据源，连接检查均通过；主应用 `/health` 返回 `status=ok`、`engine.ok=true`，引擎 `/healthz` 返回 `ok`。开发前端已实际登录。

| 服务 | 地址或位置 |
| --- | --- |
| 开发前端（热更新） | `http://127.0.0.1:5173/front/` |
| 主应用 API | `http://127.0.0.1:8000` |
| 审核引擎 | `127.0.0.1:13307`，启用随机共享令牌 |
| 引擎指标 | `127.0.0.1:13317/metrics` |
| 远端开发元数据库 | MySQL 内的 `yearning_local_dev_20261204`，独立账号仅获该库权限 |
| 业务数据源 | 已注册远端 MySQL、MongoDB、Redis 单机、Redis Cluster，默认绑定管理员审核及执行流程 |
| MongoDB 开发库 | `yearning_dev`；应用账号 `yearning_test`，认证库同名 |
| 云 MongoDB | `Cloud MongoDB cmgo-890wgnkx_0`，本地直接访问两个私网节点，认证库 `admin` |
| 本地配置 | `C:\hub\Yearning\tmp_probe\local-development\conf.toml` |
| 部署状态与日志 | `C:\hub\Yearning\tmp_probe\local-development\` |

新建开发库的初始登录账号为 `admin`，密码为 `Yearning_admin`。已有根目录 `conf.toml` 保留；本次启动显式使用专用配置。私密目录关闭继承，仅当前用户和 SYSTEM 可读写，配置、随机主密钥和数据源密码均在忽略目录内。

自建服务器数据库仍仅监听 loopback。开发辅助程序校验此前记录的 SSH 主机密钥，以内存中输入的 SSH 密码建立连接，转发本机 `13306`、`16379`、`17001–17006`、`27317` 到服务器相同端口。Redis Cluster 因返回 loopback 节点拓扑而需要全部六个同端口隧道；客户端端口显示 `127.0.0.1`，实际数据位于远端。集群总线无需转发。云 MongoDB 由本地开发应用直接连接，使用当前可达的私网网络。

本次未启动本地数据库。此前本机六节点 Redis 测试集群经逐一认证及配置路径核对后执行 `SHUTDOWN SAVE`，数据文件保留；其他历史测试进程未纳入此次部署管理。远端环境详情见 [Compose 验证报告](engine-refactor/remote-source-validation-2026-12-04.md)。

## 停止与恢复

停止本次开发服务及 SSH 隧道，不停止服务器容器或删除数据：

```powershell
Set-Location C:\hub\Yearning
.\tmp_probe\stop_remote_development.ps1
```

恢复运行（先确保上一实例已停止；输入服务器 SSH 密码，不会存储该密码）：

```powershell
Set-Location C:\hub\Yearning
& 'C:/Users/Administrator/.workbuddy/binaries/python/envs/ansible/Scripts/python.exe' -X utf8 tmp_probe/start_remote_development.py
```

启动脚本运行期间需保留该进程。它管理前端、主应用、引擎及隧道；SSH 断线会尝试重连，不能重连或子服务退出时停止其管理的开发进程，数据库数据保留。重复启动沿用随机主密钥、远端元数据库与已注册数据源。初始密码更改后应相应调整辅助脚本的登录步骤。

前端修改由 Vite 自动更新；后端或引擎改动后，停止服务、重新构建并恢复：

```powershell
$env:CGO_ENABLED = '0'
go build -mod=readonly -o tmp_probe/Yearning-local-dev.exe .
Push-Location engine
go build -mod=readonly -o ../tmp_probe/engine-local-dev.exe ./cmd/engine
Pop-Location
```

## MongoDB 接入检查（同日补充）

在原服务器 Compose 项目中添加 MongoDB 单机，实际版本为 `8.0.38`，镜像固定为 `mongo@sha256:9441accde1ef1963cd2c03f8b375d0e68fd0eec1ee087fb5735a4a688023e4f4`。只发布 `127.0.0.1:27317`，独立持久化卷，容器上限 768 MB；应用账号仅获 `yearning_dev` 库的 `readWrite` 和 `dbAdmin` 角色。部署与恢复命令见 [Compose 说明](../docker/source-validation/README.md#mongodb-开发数据源)。

实际检查结果：

- 服务器 9 个容器全部 `healthy`；MongoDB 认证后读取初始化保留文档成功，未认证读取返回拒绝（错误码 13）。
- 本地应用 MongoDB 连接检查通过，数据源 ID 为 `pg8x`；原有 MySQL `quT4`、Redis 单机 `37rr`、Redis Cluster `sXpb` 均保留并重新通过连接检查。
- 应用数据库发现返回 `yearning_dev`，集合发现返回 `connection_checks`；2026-12-04 19:44（Asia/Shanghai）的健康检查返回 `status=ok`、`engine.ok=true`。
- 辅助启动程序已加入 MongoDB 转发与幂等登记，并重启本地开发服务完成接入。停止程序已修正虚拟环境 Python 转向实际解释器后的身份核对。此次没有启动本地 MongoDB。

应用侧检查结果保存在私密运行目录的 `mongo-connection-check.json`。MongoDB 应用凭据单独保存在该目录的 `mongo-credentials.json`，root 密码仅在服务器私密目录中。

## 云 MongoDB 接入（同日补充）

已通过应用 API 添加 `Cloud MongoDB cmgo-890wgnkx_0`，数据源 ID 为 `a7hY`，绑定现有管理员审核及执行流程。地址为 `10.41.152.14:27017,10.41.152.11:27017`，保留 `replicaSet=cmgo-890wgnkx_0`、默认库 `test`、认证库 `admin`。地址字段不含账号密码，密码通过独立字段交给应用加密保存；部署文档不记录密码。

2026-12-04 19:48（Asia/Shanghai）实际检查：两个节点从本地 TCP 可达，应用认证连接通过，数据库发现与集合发现接口成功，当前数据源总数为 5。`test` 当前不在数据库发现结果中，对该库的集合查询返回空列表；没有为验证创建云端集合或写入业务数据。主应用和引擎健康正常。脱敏检查记录保存在私密运行目录的 `cloud-mongo-connection-check.json`。

## 环境归属修复（同日补充）

数据源的 `idc` 已填写 `Remote development`，但先前系统环境列表只有 `Aliyun`、`AWS`，导致环境选择和归属展示不完整。现已将 `Remote development` 加入系统环境列表，5 个数据源均归属该环境，并补齐 `test` 标签。启动辅助程序会在环境缺失时创建它。

同时修复 `/api/v2/manage/db` 列表漏选 `environment_tag`、`is_production` 字段的问题，避免编辑表单读不到已有值。本地后端已重新构建并启用。应用接口确认按 `Remote development` 筛选返回全部 5 个源，各源标签均为 `test`；脱敏检查结果保存在私密运行目录的 `environment-check.json`。刷新前端后可在环境筛选和编辑表单中看到该环境。

开发环境启动、连接和元数据发现检查已完成。本轮未重新执行上一轮完整集成测试、MongoDB 故障恢复或生产负载压测。自建源依赖 SSH 隧道，云 MongoDB 依赖本机到其私网节点的网络连接。

## SQL 文件审核错误定位（同日补充）

针对用户提供的 `tsp.sql`，通过应用 `/api/v2/fetch/test` 复现四条“不支持安全原生审核”。文件中的四条 INSERT 显式引用 `tsp.sys_authorities` 或 `tsp.sys_role_authorities`；当前远端 MySQL 数据源账号可见的数据库列表中没有 `tsp`。单条 `INSERT INTO tsp.sys_authorities(id) VALUES(1)` 同样触发该错误，说明此复现不依赖复杂 SELECT。

审核守卫此前将目录查询无结果、目录读取失败和不安全对象统一归类为“不支持安全原生审核”。现将目录查询无结果报告为“表信息不可用”，附上被引用的库表名，并提示检查表是否存在、账号可见性以及 SQL 中的库名。目录查询出错报告为“元数据读取失败”；不向客户端返回驱动原始错误。未知函数、危险函数及不安全视图继续被原安全检查拦截。

实际验证使用 `146.56.205.86` 上的独立空库 `tsp_audit_probe_18ee0d298eb9c4b0`，只创建两张适配列结构的测试表，将 SQL 副本的库名替换为该测试库。四条语句均通过安全守卫、MySQL 原生预编译、JSON EXPLAIN 和新版引擎 HTTP 审核；原文件仍返回四条明确的“表信息不可用”。危险内置函数、未知函数和已有带副作用的视图均保持拦截。验证后两张测试表的行数均为零，未执行业务 SQL。

此验证证明当前文件的语法结构可审核，不代表实际业务库的表结构、约束或数据已通过审核。正式审核仍需选择能访问真实 `tsp` 表的数据源；文件中的显式库名前缀不会随页面选择的数据库自动改变。
