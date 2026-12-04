# 远端 Compose 真实数据源验证记录（2026-12-04）

## 验收结论

已在用户改指定的 `146.56.205.86` 完成 Redis 单机、Redis Cluster（3 主 3 从）及 MySQL 的独立 Compose 部署、真实项目测试和故障验证。最终 10 组测试各运行 3 轮、启用随机顺序，合计 **210 个通过事件、0 失败、0 跳过**。数量包含父用例和子用例，不等同于独立测试函数数。

另行完成一次真实集群主节点停止及副本晋升、Redis/MySQL 重启持久化检查；故障恢复后重新执行完整 10 组三轮测试。最终证据采集时间为 **2026-12-04 18:24:08（Asia/Shanghai）**，8 个容器全部 running / healthy，14 个数据及集群通信端口均仅监听 `127.0.0.1`。

原服务器 `43.132.213.165` 在 SSH 密钥交换阶段关闭连接，未进入密码认证，也未执行部署。用户随后指定新服务器，本报告的远端成功结果全部来自 `146.56.205.86`。

## 部署与保留资源

| 项目 | 实际状态 |
| --- | --- |
| 主机与用户 | `146.56.205.86`，`ubuntu` |
| 系统 | Ubuntu 24.04.5，Linux 6.8，x86_64 |
| 容器运行时 | Docker 29.10.1，Compose 5.8.1 |
| 专用目录 | `/home/ubuntu/yearning-source-validation-20261204` |
| Compose 项目 | `yearning-source-validation` |
| Redis 单机 | 7.4.12，`127.0.0.1:16379` |
| Redis Cluster | 7.4.12，6 节点，`127.0.0.1:17001–17006`，通信端口 `27001–27006` |
| MySQL | 8.4.13，`127.0.0.1:13306`，ROW / FULL binlog |
| 持久化 | 单机、各集群节点和 MySQL 均使用独立卷；Redis 开启 AOF |

实际镜像按摘要固定，后续重复部署沿用当前摘要：

```text
redis@sha256:6b645a37f49b0546582468706b32e71a8b7fbb5ba4583d0f9e27a8004716b738
mysql@sha256:dda33f32f0a2dce4cdbf3ffc3ea4db2a99d8f3fa4f22ad41986995f5b9fa46e5
```

首次检查时主机约有 7.6 GiB 内存、41 GiB 可用磁盘，没有既有 Docker 容器或卷。部署使用独立项目和端口，Redis 采用 Linux host 网络并绑定 loopback，MySQL 只发布 loopback 端口。集群测试程序在同一服务器运行，以便跟随返回的 loopback 拓扑访问节点。

测试凭据在服务器上随机生成并保留，未使用 SSH 密码作为数据库密码。`private/` 权限为 `0700`，`private/credentials.json` 和 `private/validation.env` 为 `0600`。供容器读取的挂载文件为 `0644`，其宿主父目录仍为 `0700`。MySQL 的 `yearning_test` 是专用测试账号；root 仅保留 `localhost`，错误测试密码实际被拒绝。凭据值不写入仓库或报告。

容器、数据卷、随机测试库、键和 canary 数据均已保留。部署与复验入口见 [环境说明](../../docker/source-validation/README.md)，服务器目录中执行 `sh deploy.sh`、`python3 run.py` 即可复验。该部署提供测试数据源，不代表 Yearning 主实例已经上线。

## 最终真实源测试

5 个 Linux amd64 / CGO=0 测试程序构建成功，远端运行产物的 SHA256 与本地逐一相符。以下为最终一次 `evidence/run-20261204T102406Z/` 的三轮合计，所有组退出码均为 0；先前失败记录另行保留，未混入通过统计。

| 测试组 | 主要覆盖 | 通过事件 | 失败 | 跳过 |
| --- | --- | ---: | ---: | ---: |
| redis-engine | 单机审核、执行、查询、恢复候选 | 21 | 0 | 0 |
| redis-lua | Lua 执行、前后快照、恢复边界及大小预算 | 84 | 0 | 0 |
| redis-lost-ack | 真实 EXEC 提交后丢弃响应，禁止自动重放 | 3 | 0 | 0 |
| redis-query | 单机查询与脱敏 | 3 | 0 | 0 |
| cluster-engine | 三主路由、同槽写入、跨槽拒绝、错误类型、24 路并发单次计数、认证及 DB0 | 21 | 0 | 0 |
| cluster-metadata | 所有主节点元数据扫描 | 3 | 0 | 0 |
| cluster-query | 集群查询与脱敏 | 3 | 0 | 0 |
| mysql-audit | 原生审核、执行、事务及回滚边界 | 60 | 0 | 0 |
| mysql-guard | 真实查询防护 | 6 | 0 | 0 |
| mysql-masking | 脱敏、防护与并发查询 | 6 | 0 | 0 |
| 合计 | 10 组，每组 3 轮 | **210** | **0** | **0** |

## 实际故障与持久化验证

1. **Redis 已提交但客户端未收到响应。** 新增故障代理将请求转发到真实 Redis，读取实际 EXEC 返回后断开客户端。断言执行状态为 unknown、影响数量未知，保留需人工审批的前镜像恢复候选；真实数据只增加一次，写请求和成功提交计数均为 1，没有自动重放。本组包含在上述三轮统计中。
2. **集群主节点停止。** 显式开启专用 Compose 故障测试，停止当时的主节点 `127.0.0.1:17001`，实际观察 `127.0.0.1:17006` 晋升。故障期间的写入在提交前失败、影响数为 0；晋升后 canary 仍为 0，新建客户端发起的新操作使其恰好变成 1。清理函数恢复停止的节点，随后完整拓扑及业务复验通过。该故障用例单独运行 1 次，约 14 秒，`FAULT_EXIT 0`。日志中的连接拒绝是预期注入结果。
3. **Redis/MySQL 重启。** 先写入随机 canary，实际重启两个容器，等待全部 8 个容器健康，再读取并逐值核对，Redis 和 MySQL 数据均保留，`RESTART_EXIT 0`。该检查独立于 210 个通过事件。

保留的故障 canary：

```text
Redis failover: yearning:redis-failover-test:3d7cd9ee6de204b5855c118c7d83f9e0:0
Redis restart:  yearning:restart-test:75af3aceac2b4748ba1eb4c078f01bf5
MySQL schema:   restart_75af3aceac2b4748ba1eb4c078f01bf5
```

## 发现、修复与复验

| 问题 | 实测现象及最终处理 |
| --- | --- |
| 挂载文件权限被 umask 收紧 | `umask 077` 使首次创建的配置成为 `0600`，Redis 服务用户无法读取，MySQL 初始化 SQL 也未能完成。配置生成后显式设置文件权限，重复执行同样纠正权限；私密父目录维持 `0700`。修复后全部容器启动和重启检查通过 |
| MySQL 首次初始化中断 | 数据目录已建立但测试账号缺失，不能仅凭数据库健康判断测试就绪。部署脚本检查账号，仅在缺失时用保留的初始化 SQL 补建，保持原随机密码；最终审核、防护和脱敏三组通过 |
| 集群副本登记存在等待窗口 | 本机预验曾在 `cluster_state:ok` 后立即检查副本而失败。部署现等待六节点均看到连续完整的 16384 槽、每段一主一从，再运行测试；远端部署及故障恢复后的复验均通过 |
| 保留测试夹具达到单机内存上限 | 多次运行大值快照测试使原 64 MB 单机预算耗尽。单机调整为 `maxmemory 256mb` / 容器 512 MB，集群各节点保持 64 MB / 192 MB，继续采用 `noeviction`，没有删除已有数据。故障恢复后的最终三轮全部通过 |
| 脱敏测试夹具与既有规则不一致 | 首轮本机验证错误地按返回列 `value` 配置脱敏词，现按实际键名/字段名规则使用 `:email` 键和 `email` 词表。未因此修改产品脱敏逻辑，真实单机和集群查询复验通过 |
| MySQL root 远程账号范围过宽 | 移除专用实例中不必要的 `root`@`%`，保留 `root`@`localhost`；实际账号清单和错误密码检查通过 |

本轮产品侧改动集中于新增真实集群/故障测试、既有 Redis 集成测试读取密码的支持，以及隔离部署和证据工具；本表与既有安全修复报告按各自范围阅读。

## 证据

最小可复核证据已保存于 [远端验收证据目录](evidence/remote-source-20261204/README.md)：

- [最终摘要](evidence/remote-source-20261204/final-summary.json) 与 [各组结果](evidence/remote-source-20261204/results.json)：时间、通过/失败/跳过、运行程序摘要和每组退出码。
- [最终逐组原始输出](evidence/remote-source-20261204/tests/)：10 组测试三轮输出，包含 shuffle 种子及用例结果。
- [主节点故障输出](evidence/remote-source-20261204/cluster-failover.txt) 与 [重启结果](evidence/remote-source-20261204/restart-result.json)。
- [最终部署及复验输出](evidence/remote-source-20261204/final-check.txt)、[容器状态](evidence/remote-source-20261204/compose-health.json)、[监听端口](evidence/remote-source-20261204/listeners.txt) 和 [实际版本](evidence/remote-source-20261204/versions.txt)。

完整远端证据仍位于服务器 `evidence/`。本地完整下载归档为忽略目录中的 `tmp_probe/remote-source-validation/remote-evidence.tgz`，不含 `private/`，SHA256 为：

```text
a3b65fa5cb7bd2725a9d9b704d397de4eaaa81bb443e2f7a5d3de171e7cce33c
```

归档下载后摘要核对一致，解包前检查路径与文件类型。最终采集时对 58 个已生成证据文件逐一检查四个生成密码的精确值，命中为 0；该结果不代表仓库历史或其他秘密的完整扫描。

## 验收边界

- 六个集群节点均在同一服务器；已验证进程级主节点停止和副本晋升，未验证跨主机灾难、全部网络分区或所有中断时序。
- 本环境采用 loopback 加密码，未配置数据源 TLS。集群返回 loopback 拓扑，当前配置用于同机测试；不能直接作为外部客户端的生产集群配置。
- 测试数据持续保留，大值夹具会累积内存和磁盘占用；后续长期反复执行需调整预算或经授权处理专用夹具。此次重启验证不等同于断电或磁盘故障恢复验证。
- 该远端验收补齐 Redis 集群、指定 Redis/MySQL 真实源和上述故障场景。既有报告中的主应用元数据库部署阻塞、真实 Doris、MongoDB 全拓扑及生产容量压测等事项，仍按各报告的范围和状态处理；不据此声明所有历史风险归零。
