# 真实数据源 Compose 验证环境

此目录为独立测试环境，适用于 Linux Docker Engine 和 Compose v2 及以上版本。已在用户指定的 `146.56.205.86` 部署，实际结果见 [本轮验证报告](../../docs/engine-refactor/remote-source-validation-2026-12-04.md)。

| 服务 | 服务器本机端点 | 持久化 |
| --- | --- | --- |
| Redis 单机 | `127.0.0.1:16379` | AOF、独立卷 |
| Redis Cluster，3 主 3 从 | `127.0.0.1:17001` 至 `17006` | 每节点独立 AOF 卷 |
| Cluster 节点通信 | `127.0.0.1:27001` 至 `27006` | 不发布公网端口 |
| MySQL | `127.0.0.1:13306` | 独立卷、ROW binlog |
| MongoDB（可选扩展） | `127.0.0.1:27317` | 独立数据卷、认证 |

Redis 使用 Linux host 网络并绑定 loopback，供同机测试程序跟随集群拓扑访问。MySQL 仅发布 loopback 端口。测试程序必须在这台 Linux 主机执行。

## 部署

将本目录文件放到一个新的专用目录，例如 `/home/ubuntu/yearning-source-validation-20261204`。先检查现有容器、可用资源和上述端口，然后在有 Docker 权限的用户下运行：

```sh
chmod 700 /home/ubuntu/yearning-source-validation-20261204
cd /home/ubuntu/yearning-source-validation-20261204
sh deploy.sh
```

脚本生成四组独立随机密码，写入 `private/`；目录权限为 `0700`。`credentials.json` 与 `validation.env` 权限为 `0600`。配置中的 Redis 密码和 MySQL 启动 secret 通过文件挂载，容器可读取相应文件。密码不会写入 Compose 文件或打印到终端。

首次拉取 `redis:7.4`、`mysql:8.4` 后，脚本将实际镜像摘要保存到 `.env`，后续按摘要启动。会等待容器健康、完整槽覆盖和所有节点看到副本拓扑，再记录集群检查结果。重复执行保留密码和数据，更新受管理的 Redis 配置，不重建已有集群，不删除卷。MySQL 初始化如被中断，脚本在确认测试账号不存在后补建；root 仅保留容器本地登录。

Redis 单机的 `maxmemory` 为 256 MB、容器上限 512 MB；集群各节点分别为 64 MB / 192 MB。保留多轮大值快照夹具会累积内存，达到上限时采用 `noeviction` 拒绝写入。后续长期反复验收需根据保留量调整预算。

## 测试

从当前代码构建以下 Linux amd64 测试程序，上传到部署目录的 `bin/`。服务器架构需要先确认；其他架构应相应修改 `GOARCH`。

```sh
# 在项目根目录，使用项目 go.mod 指定的 Go 版本。
mkdir -p docker/source-validation/bin
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go test -c -o docker/source-validation/bin/root-model ./src/model
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go test -c -o docker/source-validation/bin/root-personal ./src/handler/personal
cd engine
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go test -c -o ../docker/source-validation/bin/engine-server ./internal/server
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go test -c -o ../docker/source-validation/bin/engine-rediscmd ./internal/rediscmd
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go test -c -o ../docker/source-validation/bin/engine-queryguard ./queryguard
```

在服务器执行：

```sh
chmod 700 bin/*
python3 run.py
```

执行 10 组真实源测试，每组 3 轮、随机顺序；任何失败、跳过或未实际运行均判定不通过。包括单机执行与 Lua、真实提交后丢弃确认、集群每个主节点的同槽写入和恢复候选、跨槽拒绝、错误类型、并发增量记账、认证、DB0 限制、全部主节点元数据扫描、查询脱敏，以及 MySQL 原生审核、查询防护和并发脱敏。

MySQL 测试用户仅用于此独立容器，具有创建测试库、表、视图和函数所需的权限。测试会创建并保留随机命名的数据库和键。已有源码测试中包含的精确键删除/修改验证仍会执行。

日志保存于 `evidence/run-<UTC时间>/`，密码在落日志前替换。`results.json` 记录每组退出码及通过、失败、跳过事件数。部署证据另含 `compose-ps.json`、`cluster-check.txt`、`images.env` 和 `listeners.txt`。

专用环境的故障与重启验证（会短暂停止一个集群主节点，然后恢复；重启 Redis 单机和 MySQL）：

```sh
. ./private/validation.env
YEARNING_COMPOSE_FAULT_TESTS=1 ./bin/engine-server -test.run='^TestRedisClusterFailoverLive$' -test.v -test.count=1 -test.timeout=3m
python3 restart-check.py
```

故障测试确认停止后的操作未提交、未自动重放，副本晋升后的新操作恰好执行一次。重启检查保留并核对随机 canary 数据。执行后再次运行 `sh deploy.sh`、`python3 run.py`，检查恢复后的完整拓扑和业务行为。`capture.py` 用于本次留存流程的最终证据汇总，会核对 `evidence/cluster-failover.log` 和 `evidence/restart-check.log` 的成功标记。

停止时运行 `docker compose stop`，保留全部卷。恢复时运行 `sh deploy.sh`。本流程不执行 `down -v`。

## MongoDB 开发数据源

在同一服务器目录上传 `compose.mongo.yaml`、`prepare-mongo.py` 和 `deploy-mongo.sh` 后执行：

```sh
sh deploy-mongo.sh
```

此扩展仅启动 MongoDB，首次将 `mongo:8.0` 解析为镜像摘要并保存在原 `.env`，保留已有 Redis/MySQL 容器。MongoDB 使用 768 MB 容器内存上限、256 MB WiredTiger 缓存；只发布服务器 loopback 的 `27317` 端口。随机 root 与应用密码分别保留在 `private/mongo-credentials.json`（0600），不会写入命令行。应用账号为 `yearning_test`，认证库与业务库均为 `yearning_dev`，仅获该库 `readWrite`、`dbAdmin` 角色。初始化创建 `connection_checks` 集合，健康检查实际认证并读取其中的保留记录。

MongoDB 扩展的查看、停止和恢复需带上两个 Compose 文件：

```sh
docker compose -f compose.yaml -f compose.mongo.yaml ps
docker compose -f compose.yaml -f compose.mongo.yaml stop mongodb
sh deploy-mongo.sh
```

本地开发通过 SSH 转发 `127.0.0.1:27317` 到服务器同端口；MongoDB 数据保存在服务器。旧的 210 条通过事件只覆盖 Redis/MySQL，不包含本次 MongoDB 接入。MongoDB 的部署就绪检查与应用连接检查单独记录于 [本地开发部署记录](../../docs/local-development-2026-12-04.md)。
