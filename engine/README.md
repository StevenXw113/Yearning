# Yearning 数据引擎

状态：现行引擎说明。[文档导航](../docs/README.md) / [主程序引擎边界](../src/lib/dbengine/design.md)。

MySQL、PostgreSQL 审核连接工单的真实数据源。数据库原生协议负责语法校验，项目自身维护审核规则；审核不执行待审变更。

## SQL 审核链路

1. 按数据源连接目标数据库，并从固定连接读取会话词法设置（MySQL `sql_mode`；PostgreSQL `standard_conforming_strings`）。
2. `internal/sqltext` 只负责语句边界、标识符和规则需要的词法信息，不判断完整 SQL 语法。
3. `internal/sqlcheck` 执行普通审核规则，命名、注释、索引等继续使用 `AuditRole` 开关及 error/warn/observe 级别；`dba` 包独立识别高危操作并要求特批。与特批重叠的历史删除表、删除库、TRUNCATE 开关由服务入口归一化处理，不改变普通规则。
4. MySQL 驱动发送 `COM_STMT_PREPARE`，PostgreSQL 驱动发送 Parse/Describe；随后释放预处理语句。不会执行待审 SQL，也不会通过临时执行 DDL 或回滚 DDL 来检查语法。
5. DML/SELECT 使用不含 ANALYZE 的原生 JSON EXPLAIN。INSERT VALUES 按元组计数；其他语句读取执行计划估算行数，执行时再次核对真实影响行数。

连接失败、校验失败、不支持预处理或执行计划失败均明确阻断，不回退到离线“通过”。原生预处理对不同类型语句的名称解析深度由数据库决定；它不模拟整单执行后的目录状态。

## 行为边界

- MySQL、PostgreSQL 审核和查询预检均需要 `source` 与 `schema`。主程序已在查询预检中传递当前数据源；查询预检仍只返回语句及敏感字段词表，实际取数在主程序执行。
- 同一工单中新建表后立即写入该表，可能因审核时对象尚不存在而被原生检查拒绝，应拆为建表与后续变更工单。审核不会为了让后续语句通过而创建模拟对象。
- SET、USE、动态执行、过程、函数、触发器和事件正文暂不提供完整审核，明确拒绝。MySQL 可执行注释也会被拒绝，需展开为普通 SQL 后提交。普通字符串、注释、PostgreSQL dollar quote 与嵌套块注释按方言处理。
- PostgreSQL 表/列注释使用同工单的 `COMMENT ON TABLE/COLUMN ... IS ...` 检查；MySQL 使用定义内 COMMENT。保留字检查从目标数据库目录读取。
- 原先缺少消费者的 9 项规则已补齐，只有废弃的 3 个 OSC 参数删除；当前范围见[规则补齐与参数说明](../docs/engine-refactor/rule-completion-and-postgres-parameters.md)。当前 SQL 规则映射见 [RULES.md](./RULES.md)。
- Doris 的建表策略保留在 `internal/dorischeck`；MongoDB、Redis 分别使用各自规则包与驱动。

## 接口

引擎通过 HTTP 提供 `Check`、`Query`、`Exec`、`MergeAlterTables`，按 mysql / postgres / mongodb / redis / doris 分派，未知类型拒绝。

高危操作必须提供完整 DBA 特批凭据，应用和引擎均在执行前校验；普通错误与特批记录分开，特批不豁免普通 error，也不扩大已支持语法或命令范围。详见 [DBA 特批策略](../docs/engine-refactor/dba-approval.md)。

`Exec` 使用原生预处理后执行，固定连接贯穿逐条执行；DML 事务开启时，失败或真实影响行数超限回滚事务。未开启事务的已生效语句仍可能保留变更。

`MergeAlterTables` 只做词法拼接及已知冲突检查，结果须经过后续原生审核；自身接口不宣称提供完整语法校验。

## MySQL 回滚

`backup=1` 时优先使用 ROW/FULL binlog 行镜像，要求数据源账号具备复制权限；不可用时使用前镜像方案。前镜像只接受能安全定位的单表、带 WHERE 的 UPDATE/DELETE，以及显式主键字面量 INSERT。多表、主键修改、CTE、REPLACE、ON DUPLICATE KEY UPDATE 等不安全形态不会生成推测回滚 SQL。回滚缺失或截断会返回告警。

## 规则开发

SQL 策略写在 `internal/sqlcheck`，在 `internal/server/rules.go` 中连接现有开关；补充正反用例与方言边界测试。删除库、表等通用策略见 [customrules/README.md](./internal/customrules/README.md)。MongoDB / Redis / Doris 规则清单见 [SELF_RULES.md](./SELF_RULES.md)。

规则全部随引擎编译，不再从外部项目同步。没有外部审核框架、生成规则 protobuf 或内化 SQL 解析器依赖。`go-mysql` 的间接 parser 常量依赖用于 binlog 协议，不承担 SQL 审核解析。

## 构建与测试

```sh
cd engine
go build ./cmd/engine
go test ./...
```

真实 SQL 回归需设置专用测试数据源 `YEARNING_NATIVE_MYSQL_DSN`、`YEARNING_NATIVE_POSTGRES_DSN`。前者指向可写的 `native_audit` 测试库，后者指向 PostgreSQL 的 postgres 库并使用 `native_audit` schema。测试会重置该专用 schema 内的 fixture，勿指向业务环境。MySQL 前镜像回滚集成测试另使用 `YEARING_TEST_DSN` 的 demo 库。
