# Doris 重构、部署与数据源接入记录

日期：2026-12-05（Asia/Shanghai）。用户要求重构 Doris 引擎并接入真实数据源，后指定先在 `146.56.205.86` 部署 Doris。

参考材料为 `C:/work/dp/deliverables/doris-sql-audit-rule-design.md`。本文记录实际实现范围，参考文档中的规划不等于已交付能力。

## 实际部署

| 项目 | 结果 |
| --- | --- |
| 服务器 | `ubuntu@146.56.205.86` |
| 目录 / Compose 项目 | `/home/ubuntu/yearning-doris` / `yearning-doris` |
| 版本 | Apache Doris 2.1.11；FE/BE 构建标识 `doris-2.1.11-rc01-97b77e6cda` |
| MySQL 协议 VERSION() | `5.7.99`，不能据此推断 Doris 产品版本 |
| 节点 | 单 FE + 单 BE，均 healthy；SHOW FRONTENDS/BACKENDS 的 Alive=true |
| SQL / HTTP | 服务器回环 `19030` / `18030`；由 SSH 转发给本地平台 |
| 持久化 | FE 元数据、FE 日志、BE 存储、BE 日志独立命名卷 |
| 开发库 | `yearning_doris_dev`，空表 `connection_checks` |
| 账号 | 独立随机口令的 root/admin、开发库变更账号、开发库只读账号 |

FE 和 BE 镜像摘要、资源限制、配置和可重复部署程序见 [部署目录](../../docker/doris/README.md)。检查时 FE 约 599 MiB、BE 约 992 MiB；主机可用内存约 4.5 GiB，磁盘可用约 26 GiB。原 MySQL、MongoDB、Redis 及六节点 Redis Cluster 容器保持运行。

选择官方可取得的固定 2.1.11 镜像。此实例不是参考文档中的社区 4.1.5 或华为 2.0.13，未据此宣称这些版本兼容。

## 平台登记

| 名称 | ID / source_id | 用途 |
| --- | --- | --- |
| Remote Doris change | `6` / `3u4u` | 变更，账号 `yearning_change`，is_query=0 |
| Remote Doris query | `7` / `3Jdm` | 只读查询，账号 `yearning_query`，is_query=1 |

两者 DBType=4，地址为本地 `127.0.0.1:19030`，环境为 Remote development / test，绑定已有 Remote development approval 流程及新建规则集 `Doris development baseline`（ID=1，dialect=doris、scope=data_source）。规则要求分桶，提示显式 KEY 模型、桶数上限 32 和副本数基线 1，并禁止 TRUNCATE。副本数 1 仅用于当前开发实例。

原有 5 个数据源保留，现有数据源总数为 7。主程序、引擎和前端已通过本地开发启动器重启；元数据库在切换前备份到受保护的本地运行目录。运行凭据及备份不纳入版本控制。

本地前端 `http://127.0.0.1:5173/front/`，API `http://127.0.0.1:8000`。SSH 转发和本地平台依赖开发启动器；远端 Doris 容器配置为 unless-stopped。

## 代码变化

- 主程序提供 Doris 专用连接校验、10 秒连接探测、独立重试策略；元数据沿用共享 SQL 方法并过滤 Doris 系统库。
- MySQL 驱动仅在 Doris 数据源启用参数插值，兼容 FE 的 MySQL 协议，避免元数据参数查询依赖通用预编译协议。
- 审核、查询、执行使用 Doris 独立固定会话，读取目标 sql_mode；不套用 MySQL 的 BEGIN/PREPARE 审核与事务回滚假设。
- 审核记录增加 `doris_findings`，包含 rule_id、status、reason、risk、action、message。命中和未知信息也进入现有 error 展示，保留现有接口使用方式。
- 显式列的原生 OLAP CREATE 检查分布、桶数、副本和 KEY 模型；DML 结合目标表结构、KEY 模型、WHERE 范围及 INSERT 列清单检查。Unique UPSERT、Aggregate 重复聚合给出语义提示；无法证明安全的部分列写入拒绝执行。
- 所有 INSERT/UPDATE/DELETE 均进入平台 DBA 特批；执行前按实际会话词法再次检查。审批不覆盖 DENY。
- Doris 不使用通用审批逻辑清除规则开关；显式禁止 TRUNCATE 在审核和执行前复核中均保持 DENY。
- SELECT/INSERT 审核只规划 EXPLAIN，依赖限定为可核实的原生基表和允许的内置函数。外部访问、UDF、会话覆盖、导入导出和异步操作不通过普通工单执行。
- 结果区分 not_started/failed/partial/unknown/succeeded；错误或未知中止后续语句，禁止盲目重试，不声称已提交语句自动回滚。UPDATE/DELETE 不把协议 affected rows 当真实修改量；INSERT 以同会话 SHOW LAST INSERT 的有效事务号与 VISIBLE 状态核实终态，缺失证据或 COMMITTED 标为 unknown。

## 已完成的检查

以下为编译与部署就绪检查，未新增或运行测试套件：

- `engine/`：`go build -mod=readonly ./...`，以及 `go build -mod=readonly -o ../tmp_probe/engine-doris.exe ./cmd/engine` 成功。
- 主程序：`go build -mod=readonly -o tmp_probe/Yearning-doris.exe .` 成功；最终二进制已用于本地运行。
- 真实实例 FE/BE healthy、Alive=true；sql_mode 为空字符串；information_schema 返回 BASE TABLE + Doris。
- SHOW CREATE、SHOW FULL COLUMNS 成功；EXPLAIN SELECT 与 EXPLAIN INSERT 成功。EXPLAIN UPDATE/DELETE 返回不支持，因此实现不调用它们，不伪造估计行数。
- 两个平台注册账号连接成功，库、表、两个字段以及索引元数据可读取（该空表的 SHOW INDEX 返回 0 行）。业务库列表过滤内置系统库。
- 平台 `/health` 为 status=ok、engine.ok=true；`git diff --check` 无空白错误。

最终只读检查的脱敏结果见 [部署就绪证据](evidence/doris-readiness-2026-12-05.json)。

## 范围限制

当前是保守语法子集：显式列定义的 CREATE OLAP、SELECT、INSERT、UPDATE、DELETE、DROP TABLE 和受策略控制的 TRUNCATE TABLE。ALTER、分区、CTAS、LIKE、外部对象、异步任务和部分列写入尚未开放；未建立参考文档中的完整能力注册、血缘和企业治理系统。

扫描字节、内存、耗时和真实修改范围没有可靠证据时记录 UNKNOWN，不能用 EXPLAIN 输出 cardinality 或 LIMIT 冒充资源预算。执行失败后的业务恢复仍需单独方案。

本次未执行写入工单、数据正确性回归、并发压测、故障恢复或目标版本兼容认证。已有旧测试假设需要按新契约另行调整，编译成功不能替代这些验收。

## 公共接口收口（同日追加）

进一步清理了主程序接入路径：连接校验与探活、规则方言及 Definition 校验、字段与索引读取、结构审阅、查询页库表树全部通过 `dbengine.Engine`；删除 handler 内重复的 SQL/MongoDB 元数据实现及旧树方法。MongoDB 索引和 Redis 树标记的既有测试随实现迁移到 dbengine 包，没有新增测试案例，也没有执行测试套件。

查询执行新增公共 `OpenSQLQuery` / `BeginSQLQuery` 能力。SQL 连接及固定会话准备由各引擎实现；MongoDB/Redis 使用公共 Policy 选择原有命令执行器。Doris 查询直接使用固定连接，不启动 MySQL 事务。预检警告不再误作错误拦截，仍通过已有 `audit` 字段展示并保存查询日志。Redis 查询树保留 metadata_source、truncated、nodes_total、nodes_scanned 信息。

主程序重新编译后切换到本地运行版本；原有七个数据源及规则绑定保留。本次范围内的库表元数据和 SQL 会话准备不再由业务 handler 按 DBType 分派。Redis 键详情等引擎专有产品入口仍保留各自功能。

部署就绪检查结果：七个源连接均成功，可查询源的库表树可读取，Redis standalone/cluster 树上的采样与节点标记保留。通过平台 WebSocket 在 Doris 空表执行 `SELECT id,note FROM connection_checks LIMIT 1`，成功返回两个列描述、零行，携带 DORIS.QRY.001 UNKNOWN 警告；平台健康正常。两个 Doris 源的公共字段/索引接口也能读取表结构。脱敏结果见 [公共接口就绪证据](evidence/common-engine-readiness-2026-12-05.json) 与 [Doris 结构证据](evidence/doris-readiness-2026-12-05.json)。

当前平台没有 PostgreSQL 数据源，本轮 PostgreSQL 适配仅通过编译和静态核对，未做真实连接检查。未运行测试套件、写入工单或回归测试。

后续规则加载、自动任务执行、数据源请求构造和筛选入口的收口及本地版本切换见 [公共引擎接口收口](common-interface-convergence-2026-12-05.md)。
