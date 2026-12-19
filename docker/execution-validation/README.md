# 原生命令执行期间的进程故障验证

本入口在 Linux Docker 测试主机运行真实主程序和引擎，通过提单、审核、必要的 DBA 特批及人工执行接口，验证 MySQL、PostgreSQL、MongoDB、Redis、Doris 的两个故障窗口：引擎强制退出，以及主程序强制退出叠加元数据库持续不可用。该环境不覆盖 Kubernetes 主备切换。

每个窗口先确认服务端原生命令已到达，再检查平台已提交 `unknown` 保护记录。故障恢复后核对目标值、执行记录、尝试状态及审核流水，拒绝再次执行、重试和跳过。响应不完整时继续保留 `unknown`。Doris 使用重复键表，按行数和汇总值同时检查是否发生重复写入。

## 原生窗口

| 引擎 | 注入位置与观察方式 |
| --- | --- |
| MySQL | 夹具事务占用目标行；`information_schema.PROCESSLIST` 确认 UPDATE 到达后退出进程 |
| PostgreSQL | 夹具事务占用目标行；`pg_stat_activity` 确认 UPDATE 的 `wait_event_type=Lock` |
| MongoDB | 一次性实例 `fsyncLock`；`currentOp` 确认目标集合 UPDATE 活跃且等待锁 |
| Redis | 等待 MULTI 中写命令及后镜像脚本均收到 QUEUED，再暂停写入并转发 EXEC；`CLIENT LIST` 确认 `cmd=exec`、阻塞标记和两条已入队命令 |
| Doris | 隔离表执行有界的 INSERT SELECT；`SHOW FULL PROCESSLIST` 确认语句执行，并记录连接 ID |

Redis 的暂停发生在服务端接收 EXEC 后、原子应用之前。支持的单次 INCR 及其后镜像不能通过退出客户端拆成可观察的半次应用；解除暂停后可能写入一次，即使引擎已经退出，平台也继续保留 `unknown`。该入口不把前镜像读取超时当作写入故障。提交后的确认包丢失另见[开发指南](../../docs/DEVELOPMENT.md#112-故障重验)。

组合故障会关闭主程序的全部元数据库代理连接，保持代理拒绝连接，强制退出主程序，再实际验证元数据库不可用时新进程启动失败。恢复连接后重新启动，检查没有重放或补写成功流水。

## 环境

这是专用开发环境的验证入口。需要 Python 3.10+、OpenSSL、Docker、Linux amd64 构建产物，以及以下已部署的测试容器。脚本检查 Compose 项目标签，按现有镜像摘要创建一次性实例。

| 既有测试容器 | Compose 项目 | 使用方式 |
| --- | --- | --- |
| `yearning-source-validation-mysql-1` | `yearning-source-validation` | 本机 13306；容器内 `/run/secrets/mysql-client.cnf` 提供管理连接，`native_audit` 已存在 |
| `yearning-source-validation-mongodb-1` | `yearning-source-validation` | 提供一次性 MongoDB 实例的镜像 |
| `yearning-source-validation-redis-1` | `yearning-source-validation` | 提供一次性 Redis 实例的镜像 |
| `yearning-postgres-validation-primary-1` | `yearning-postgres-validation` | 提供一次性 PostgreSQL 实例的镜像 |
| `yearning-doris-fe-1` | `yearning-doris` | 本机 19030；容器内 `/run/secrets/root.cnf` 管理隔离数据库 |

源环境说明见[数据源 Compose 环境](../source-validation/README.md)及 [Doris 开发实例](../doris/README.md)。Doris 部署目录中的 `private/credentials.json` 提供已有 admin 凭据。验证工作目录必须是独立目录，脚本将其权限设为 0700；配置、运行日志及密码文件留在其中，不提交仓库。

保留端口：18004、23306、23310、23317、15434、16380、16381、27318。脚本运行前检查占用，并对工作目录加独占锁。测试专用元数据库 `yearning_pg_ft_pv003`、账号 `pv003_runner`、MySQL 表 `native_audit.pv003_process_mysql` 或一次性容器已存在时拒绝继续，需先核对中断现场。

## 构建与执行

在仓库根目录，POSIX shell：

```sh
mkdir -p .work-engine
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o .work-engine/pv003-host .
(cd engine && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o ../.work-engine/pv003-engine ./cmd/engine)
gzip -c .work-engine/pv003-host > .work-engine/pv003-host.gz
gzip -c .work-engine/pv003-engine > .work-engine/pv003-engine.gz
```

将两个 `.gz` 上传到测试主机的独立工作目录，将本目录三个 Python 文件放在同一脚本目录。设置实际路径后执行：

```sh
export YEARNING_EXECUTION_ROOT=/absolute/path/execution-validation-runtime
export YEARNING_DORIS_VALIDATION_ROOT=/absolute/path/doris-deployment
python3 /absolute/path/execution-validation/run.py
```

脚本输出各窗口的断言结果及 MongoDB、Redis、Doris 的原生操作标识，全部通过后返回 0。普通异常也会清理自行创建的容器、元数据库、账号、测试表和 Doris 隔离库；已有部署的业务工单、审计保留在其原元数据库。运行进程若被外部强制终止，应先按项目标签 `yearning-pv003-validation` 核对残留，再人工处理；不要删除名称相似的其他资源。

`sql-faults.py` 和 `command-faults.py` 由 `run.py` 依次执行，共用同一次运行的隔离配置及进程句柄。单独执行这些片段不构成验证入口。测试保持现有审核规则，Doris 工单 INSERT 明确列名，测试通过不依赖关闭规则或放开生产权限。
