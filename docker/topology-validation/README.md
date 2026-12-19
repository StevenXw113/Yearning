# 真实拓扑切换验证

此入口在 Linux Docker 主机新建 `yearning-topology-validation` 隔离项目，顺序验证四种源。既有数据源、平台元数据库配置及工单不参与拓扑调整。该环境不覆盖 Kubernetes 主备切换。

| 引擎 | 隔离拓扑及故障 |
| --- | --- |
| MySQL | GTID 主从，强制退出旧主、人工提升从库、旧主以只读从库回归 |
| PostgreSQL | 流复制主备，强制退出旧主、提升备库、重新克隆旧节点为备库 |
| MongoDB | 三成员副本集，强制退出主节点、实际选主、原节点重新加入 |
| Doris | 三个可选举 FE、三个 BE，强制退出 FE 主节点、实际选主及单 BE 不可用 |

每种源通过真实引擎创建随机表或集合，验证确认成功、提交后 HTTP 响应丢失、旧端点拒绝、新端点写入及节点恢复。切换前等待目标数据完成复制；切换后核对只写入一次。平台执行记录、尝试状态、流程状态及成功审计写入单独新建的 MySQL 元数据库；响应丢失保持 `unknown`，恢复后仍禁止重放。

MySQL、PostgreSQL 和 Doris 在切换后显式使用新主端点，不能据此认为产品已提供自动发现主节点或代理路由。MongoDB 使用包含全部种子节点的副本集 URI。此测试也不替代每个引擎的语句执行中途退出、异步复制数据丢失、多节点同时故障或生产容量验证。

## 执行

使用仓库当前代码编译 Linux 引擎及主程序测试入口：

```sh
(cd engine && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o ../.work-engine/topology-engine ./cmd/engine)
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go test -c -o .work-engine/topology-audit.test ./src/handler/order/audit
```

将构建产物及 `run.py` 放到测试主机。主机需要 Docker Compose、Python 3、对应镜像及足够空闲资源。Doris 单独运行，最多启动六个受内存限制的节点；不要同时运行其他故障套件。源端口和网络见 `run.py`，发生占用时先调整隔离配置。

Doris 默认每个 BE 的容器限额为 1792 MiB、原生内存检查限额为 1280 MiB，用于小数据故障验证。节点就绪还须通过真实 `information_schema` 查询；只有心跳正常不能证明元数据查询可执行。这些设置不能代替生产容量验证。

`--credentials` 指向现有专用 `docker/source-validation` 环境目录，其中 `prepare.py` 从受保护配置读取独立元数据库账号；该 MySQL 固定监听 `127.0.0.1:13306`。凭据不作为命令行参数传入。每次新建 `topology_meta_<随机编号>` 库并自动删除。

```sh
export YEARNING_TOPOLOGY_ROOT=/absolute/path/yearning-topology-validation
python3 run.py run \
  --engine /absolute/path/topology-engine \
  --tests /absolute/path/topology-audit.test \
  --credentials /absolute/path/source-validation
```

可用 `--kinds mysql,postgres,mongodb,doris` 选择子集。无显式 `YEARNING_TOPOLOGY_TARGET` 时 Go 入口跳过，不能将该 skip 视为已验证。

控制脚本按 Compose 项目标签校验容器；PostgreSQL 重新克隆前还校验待替换卷的项目标签。清理仅删除该隔离项目的容器和卷。测试失败时同样执行清理，运行日志保留在受保护工作目录；不要将包含连接配置的 `state.json`、密码、运行日志提交仓库。

若运行进程被外部强制终止，检查隔离项目后使用同一工作目录清理：

```sh
python3 run.py cleanup
```

现有 Redis Cluster 的真实节点退出入口见[开发指南](../../docs/DEVELOPMENT.md#112-故障重验)。未覆盖事项统一见[待验证清单](../../docs/PENDING_VALIDATION.md)。
