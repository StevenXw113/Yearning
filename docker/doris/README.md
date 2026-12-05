# Doris 开发实例

本目录部署 Apache Doris 2.1.11 单 FE、单 BE，供 Yearning 开发接入。镜像按摘要固定，数据、元数据及日志分别保留在 Compose 命名卷中。此配置为单副本开发环境。

## 部署

Linux x86_64 主机需要 Docker Compose、Python 3，以及足够的内存和磁盘。部署前确认 `vm.max_map_count` 至少为 200000、网络 `172.30.46.0/24` 未冲突、回环端口 18030/19030 未占用。容器内存限额分别为 FE 1536 MiB、BE 2560 MiB。

将本目录复制到服务器上的专用目录，执行：

```sh
python3 deploy.py
docker compose ps
docker compose exec -T fe mysql --defaults-extra-file=/run/secrets/root.cnf --batch -e 'SHOW FRONTENDS; SHOW BACKENDS;'
```

`deploy.py` 先创建私有凭据文件再启动 FE，防止 Docker 将缺失的挂载文件创建成目录。重复执行保留随机口令及已有卷；它按需登记 BE、创建开发库与账号。不要单独运行 `compose up` 引导空目录，也不要使用 `down -v` 清除保留数据。

| 项目 | 配置 |
| --- | --- |
| SQL | 服务器 `127.0.0.1:19030` → FE 9030 |
| 管理 HTTP | 服务器 `127.0.0.1:18030` → FE 8030 |
| 数据库 | `yearning_doris_dev` |
| 空表 | `connection_checks(id BIGINT NOT NULL, note VARCHAR(128))`，DUPLICATE KEY，1 桶、1 副本 |
| 变更账号 | `yearning_change`；仅开发库 SELECT/LOAD/ALTER/CREATE/DROP |
| 查询账号 | `yearning_query`；仅开发库 SELECT |
| 凭据 | 服务器 `private/credentials.json`，目录 0700、文件 0600 |

root 客户端配置位于 `private/root.cnf`，挂载到 FE `/run/secrets/root.cnf`。其父目录限制访问；勿把 private 目录提交到 Git 或复制到交付报告。

## 本地接入

```sh
ssh -N -L 19030:127.0.0.1:19030 -L 18030:127.0.0.1:18030 ubuntu@146.56.205.86
```

Yearning 数据源类型选择 Doris，地址填写 `127.0.0.1:19030`，分别使用变更和查询账号。当前开发启动器已经包含这两个转发，启动器运行时无需另开同端口隧道。远端容器自动重启；本地开发平台和 SSH 转发由开发启动器维持，需在 Windows 重启后重新启动。

停止实例可执行 `docker compose stop`，再次启动使用 `python3 deploy.py`。本目录不修改 Docker 镜像源配置；镜像下载取决于主机网络。已部署主机使用其原有镜像加速配置。

实际部署、平台登记与实现边界见 [2026-12-05 交付记录](../../docs/engine-refactor/doris-deployment-2026-12-05.md)。
