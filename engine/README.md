# Yearning 数据引擎

状态：现行引擎说明。[文档导航](../docs/README.md) / [主程序引擎边界](../src/lib/dbengine/design.md) / [待验证清单](../docs/PENDING_VALIDATION.md)。

MySQL、PostgreSQL 审核连接工单的真实数据源。数据库原生协议负责语法校验，项目自身维护审核规则；审核不执行待审变更。

## SQL 审核链路

1. 按数据源连接目标数据库，并从固定连接读取会话词法设置（MySQL `sql_mode`；PostgreSQL `standard_conforming_strings`）。
2. `internal/sqltext` 只负责语句边界、标识符和规则需要的词法信息，不判断完整 SQL 语法。
3. `internal/sqlcheck` 执行普通审核规则，命名、注释、索引等继续使用 `AuditRole` 开关及 error/warn/observe 级别；`dba` 包独立识别高危操作并要求特批。与特批重叠的历史删除表、删除库、TRUNCATE 开关由服务入口归一化处理，不改变普通规则。
4. MySQL 驱动发送 `COM_STMT_PREPARE`，PostgreSQL 驱动发送 Parse/Describe；随后释放预处理语句。不会执行待审 SQL，也不会通过临时执行 DDL 或回滚 DDL 来检查语法。
5. DML/SELECT 使用不含 ANALYZE 的原生 JSON EXPLAIN。INSERT VALUES 按元组计数；其他语句读取执行计划估算行数，执行时再次核对真实影响行数。

连接失败、校验失败、不支持预处理或执行计划失败均明确阻断，不回退到离线“通过”。原生预处理对不同类型语句的名称解析深度由数据库决定；它不模拟整单执行后的目录状态。

## 行为边界

- MySQL、PostgreSQL 审核和查询预检均需要 `source` 与 `schema`。查询预检返回语句及敏感字段词表；实际取数由引擎的 `Read` 接口执行，主程序管理权限、审批和审计。
- 同一工单中新建表后立即写入该表，可能因审核时对象尚不存在而被原生检查拒绝，应拆为建表与后续变更工单。审核不会为了让后续语句通过而创建模拟对象。
- SET、USE、动态执行、过程、函数、触发器和事件正文暂不提供完整审核，明确拒绝。MySQL 可执行注释也会被拒绝，需展开为普通 SQL 后提交。普通字符串、注释、PostgreSQL dollar quote 与嵌套块注释按方言处理。
- PostgreSQL 表/列注释使用同工单的 `COMMENT ON TABLE/COLUMN ... IS ...` 检查；MySQL 使用定义内 COMMENT。保留字检查从目标数据库目录读取。
- 适用范围见[审核规则与 PostgreSQL 参数](../docs/engine-refactor/rule-completion-and-postgres-parameters.md)，字段映射见 [RULES.md](./RULES.md)。
- [HBase](../docs/engine-refactor/hbase-datasource-design.md) 默认关闭。原生测试模式使用 `ENGINE_HBASE_TEST_ENABLED=true`，变更端点按 `ENGINE_HBASE_DML_GATEWAY`、`ENGINE_HBASE_DDL_GATEWAY` 隔离。mTLS 模式须配置 `ENGINE_HBASE_GATEWAYS` 和[安全网关](hbase-gateway/README.md)。管理源不接受明文；生产模式单独开启 `ENGINE_HBASE_PRODUCTION_ENABLED=true`，要求 Kerberos 和至少两个在线 RegionServer。
- Doris 的建表策略保留在 `internal/dorischeck`；MongoDB、Redis 分别使用各自规则包与驱动。

## 接口

`GET /v1/engines` 返回[公共能力目录](api/engines.go)。主程序的 `GET /api/v2/fetch/engines` 直接读取同版目录，不探测远端实例。目录声明用于展示能力，不替代身份鉴权、资源准入和连接检查。接口版本与读写路径见[调用契约](../src/lib/dbengine/design.md)。

引擎通过 HTTP 提供 `Source`、`Read`、`Check`、`Query`、`Exec`、`OSC`、`MergeAlterTables`，按 mysql / postgres / mongodb / redis / doris 分派，未知类型拒绝。`Source` 负责元数据和连接操作，`Read` 负责实际查询，`OSC` 管理引擎内的 gh-ost。接口、运行边界与新增数据源步骤见[实施指南](../docs/engine-refactor/engine-ownership-implementation.md)。

高危操作必须提供完整 DBA 特批凭据，应用和引擎均在执行前校验；普通错误与特批记录分开，特批不豁免普通 error，也不扩大已支持语法或命令范围。详见 [DBA 特批策略](../docs/engine-refactor/dba-approval.md)。

`Exec` 使用原生预处理后执行，固定连接贯穿逐条执行；DML 事务开启时，失败或真实影响行数超限回滚事务。未开启事务的已生效语句仍可能保留变更。

`MergeAlterTables` 只做词法拼接及已知冲突检查，结果须经过后续原生审核；自身接口不宣称提供完整语法校验。

## 并发与连接预算

`ENGINE_RESOURCE_CONFIG` 可指向 [`resources.example.json`](resources.example.json) 同结构的配置文件；主程序变更准入读取 `YEARNING_RESOURCE_CONFIG`。未配置时使用默认值，无效配置拒绝启动。引擎所有数据源入口共用有界准入与真实 Dial 连接预算，OSC 在实际后台迁移退出后释放名额。

默认活动请求总数 24、读取/审核及元数据/变更分别为 16/4/4，每组 8、每用户 2；等待最多 64 个、每用户 4 个、2 秒；源端 socket 总数 64、每组 16。不同数据库和账号仍共用物理组；DNS 别名、代理及集群发现节点必须配置 `groups`。

`ENGINE_GOVERNANCE_DSN` 指向所有引擎副本共用的 MySQL 资源控制库，空时复用 `ENGINE_OSC_DSN`；两者都为空仅有单进程额度。控制账号需该独立库的 SELECT、INSERT、UPDATE、DELETE、CREATE、INDEX 权限。配置摘要不一致拒绝准入；分区、强退及 unknown 不自动释放占用。正常退出或已确认 Close 的释放失败由原 owner 重试，无法确认时使用 `cmd/resourcectl` 按精确 ID 和完整证据人工对账。控制日志每副本最多 2 条连接，OSC 控制池最多 8 条，平台元数据库也需另留容量。

主程序人工、立即审批、定时、批次和自动任务均先提交持久队列及审计；启动恢复只重排尚未派发的任务，未知写入不重放。HTTP 在整个请求和响应期间持有有界槽位，满时 429；OSC 有独立有界控制槽。完整配置、维护步骤、池生命周期和分位数指标见[并发治理指南](../docs/engine-refactor/concurrency-design.md)。

## MySQL 回滚

OSC 使用 `ENGINE_OSC_DSN` 指向独立持久 MySQL 控制库，`ENGINE_OSC_KEY` 为 `openssl rand -hex 32` 生成的密钥；全部引擎副本共用。库需预先创建，账号需该库的 SELECT、INSERT、UPDATE、CREATE、INDEX 权限；引擎初始化自身 `osc_*` 表。若治理日志复用 OSC 控制库，账号还需具备上节所列的 DELETE 权限。保持 InnoDB 提交与备份的持久性，不回退或丢弃任务日志。未配置时拒绝 start；只配置一项、配置错误或密钥不匹配时引擎拒绝启动。元数据库继续使用 MySQL。

源端持久切表回执要求 MySQL 8.x / InnoDB。任意副本可读状态或保存取消意图，启动及接管只恢复对账，不重新复制。证据不足保留 unknown 和目标占用。完整状态机与证据清理规则见[实施指南](../docs/engine-refactor/engine-ownership-implementation.md)。

`backup=1` 时优先使用 ROW/FULL binlog 行镜像，要求数据源账号具备复制权限；不可用时使用前镜像方案。前镜像只接受能安全定位的单表、带 WHERE 的 UPDATE/DELETE，以及显式主键字面量 INSERT。多表、主键修改、CTE、REPLACE、ON DUPLICATE KEY UPDATE 等不安全形态不会生成推测回滚 SQL。回滚缺失或截断会返回告警。

## 规则开发

SQL 策略写在 `internal/sqlcheck`，在 `internal/server/rules.go` 中连接现有开关；补充正反用例与方言边界测试。删除库、表等通用策略见 [customrules/README.md](./internal/customrules/README.md)。MongoDB / Redis / Doris 规则清单见 [SELF_RULES.md](./SELF_RULES.md)。

规则随引擎编译。通用 SQL 语法校验依赖目标数据库原生协议；局部 DDL 字段分析不替代数据库执行语义。MySQL TIMESTAMP 默认值检查补充原生 PREPARE 的审核边界，按真实会话设置判定。`go-mysql` 的间接 parser 常量依赖用于 binlog 协议，不承担 SQL 审核解析。

## 构建与测试

```sh
cd engine
go build ./cmd/engine
go test ./...
```

真实 SQL 回归需设置专用测试数据源 `YEARNING_NATIVE_MYSQL_DSN`、`YEARNING_NATIVE_POSTGRES_DSN`。前者指向可写的 `native_audit` 测试库，后者指向 PostgreSQL 的 postgres 库并使用 `native_audit` schema。测试会重置该专用 schema 内的 fixture，勿指向业务环境。MySQL 前镜像回滚集成测试另使用 `YEARING_TEST_DSN` 的 demo 库。

OSC 故障专项设置 `YEARNING_OSC_TEST_DSN`，账号须能创建和删除独立测试库。`go test ./internal/osc -count=1` 会创建随机 `pv009_*` 库，在专用源上实际执行 gh-ost、进程退出、双向网络分区、丢弃 MySQL 切表 OK 包、持久化失败和接管竞争，并清理各用例自建库。不可指向生产实例。

共享资源故障测试同样读取 `YEARNING_OSC_TEST_DSN`，在独立 `pv008_*` 库验证 owner 竞争、正常/强制退出、控制链路 TCP 分区及状态写入失败。`YEARNING_NATIVE_POSTGRES_DSN` 用于双 owner 连接预算测试，保持 `max_connections=40`；`YEARNING_POSTGRES_VALIDATION` 指向受保护的专用 PostgreSQL 测试配置，供慢客户端、大结果、真实锁等待取消及 10/50/100/200 客户端负载测试使用。Linux 可对上述包运行 `go test -race`；主程序 race 编译需先构建并复制前端资源到 `src/service/dist`。

真实容量入口为 `go test ./internal/server -run '^TestPV008' -v -count=1`，需同时配置真实 SQL 环境及上述 OSC 测试 DSN。PostgreSQL 用例要求原规格 `max_connections=40`，验证跨池 socket 上限、10/50/100/200 客户端受控拒绝、慢上传/响应、大结果及锁等待取消；OSC 用例验证后台持续占用、同源原生变更拒绝和取消释放。共享控制库和主程序持久队列另有真实故障与部署入口测试，见[并发治理指南](../docs/engine-refactor/concurrency-design.md)。隔离环境容量测试不构成生产吞吐或任意数据形态的内存保证。
