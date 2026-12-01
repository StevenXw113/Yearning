# MySQL / PostgreSQL 原生审核迁移验证

> 状态：验收记录（仅适用于本次代码与环境）。当前行为与后续证据见[专题索引](README.md)；本文中的待办、进程和部署状态保留当时语义。

日期：2026-11-30。

SQL 审核已改为连接目标 MySQL / PostgreSQL，通过原生预处理协议校验 SQL，以不带 ANALYZE 的 JSON EXPLAIN 分析执行计划。项目自身实现规则、语句拆分和回滚所需的信息提取。

## 删除与替换

- 已删除 `engine/internal/bytebase/`、旧 `engine/internal/mysqlparse/`、规则同步与裁剪脚本。
- 两个 Go 模块的依赖清单、校验和与编译依赖树均无 `github.com/bytebase/`；引擎不再依赖生成的规则 protobuf。
- 当前实际接入的 28 类 SQL 规则映射迁移到 `internal/sqlcheck` 与整单策略；保留开关及 error/warn/observe 分组。原目录中未接入产品开关的规则未扩展为新功能。
- `internal/sqltext` 只提取词法信息，完整 SQL 语法以真实数据库为准。读取会话转义模式后处理字符串、引号、注释、分号、PostgreSQL dollar quote 与嵌套块注释。
- 审核、查询预检、执行预检、MySQL binlog 目标表提取及前镜像回滚均已迁移调用。查询预检接口新增数据源及 schema，由主程序传递。
- 旧使用说明、前端帮助及规则清单已更新；历史设计文件已标注替换情况。`src/lib/factory/fingerprint.go` 中的第三方来源注释仍保留，防回归测试也保留被禁止依赖的名字；两者均不代表引擎仍调用被删除的框架。

## 真实数据库验证

使用本地专用实例，实例与数据均保留：

| 服务 | 连接地址 | 测试范围 |
| --- | --- | --- |
| MySQL 8.0.29 | `127.0.0.1:13308` | `native_audit`、`demo` 测试库 |
| PostgreSQL 17.4 | `127.0.0.1:15433` | postgres 库的 `native_audit` schema |

真实测试覆盖：合法 SQL、语法错误、不存在的对象、WHERE 策略、警告和观察级别、INSERT 行数上限、原生执行计划估算、数据库保留字、带注释的 DROP/TRUNCATE、查询预检、SHOW、PostgreSQL 工单注释策略。

CREATE、ALTER、DROP 及 DML 均通过原生预处理审核后，直接查询数据库确认：审核未创建待建表、未增加待增列、未删除表，也未修改已有数据。

实际执行路径另外验证了事务提交、第二条语句语法失败后整体回滚、真实影响行数超限后整体回滚；MySQL 前镜像回滚的 UPDATE / DELETE / INSERT 集成测试也通过。

项目规则正反用例覆盖 27 类逐句策略，整单 ALTER 合并策略单独测试；另外覆盖 CTE 写操作、NULL 比较、PostgreSQL 类型别名、索引列数、列修改与批量加列、字符串/注释边界、只读查询约束和回滚目标表提取。

## 最终验证结果

| 检查 | 通过包 | 通过顶层测试 | 通过子测试 | 跳过 | 失败 |
| --- | ---: | ---: | ---: | ---: | ---: |
| 引擎 Go 全量回归 | 16 | 291 | 462 | 2 | 0 |
| 主程序 Go 全量回归 | 20 | 172 | 368 | 6 | 0 |

两套 Go 回归均使用 `-mod=readonly -count=1`。引擎测试启用了上述真实 SQL 数据源、MySQL 前镜像测试数据源，以及已保留的真实 Redis；主程序测试启用了真实 Redis。

跳过项为本次未配置的 MongoDB 外部集成、另一个独立回滚集成入口、主程序查询展示集成及归档/实例锁外部测试，未将其算作通过。此次没有重新运行真实 MongoDB 功能测试。

`pnpm run build` 的 TypeScript 检查和前端生产构建通过。新静态资源已复制到 `src/service/dist`，两个新版 Go 可执行程序均构建成功；`git diff --check` 通过。

## 产物与复现

本地目录：`C:/hub/Yearning/.tmpgotest/native-sql/`。

- 新引擎：`engine-current.exe`。
- 新主程序：`Yearning-current.exe`，包含本次构建的前端。
- 证据：`engine-tests-final.jsonl`、`application-tests-final.jsonl`、`test-summary.json`、`native-audit-final.log`、`frontend-build.log`、`engine-deps.txt`。
- 数据目录：`mysql-data/`、`pg-data/`；停止后可运行 `start.ps1` 恢复。连接及复现命令见同目录 `README.md`。这两个临时实例仅监听本机回环地址，使用本地测试认证。

初次迁移验证未替换运行实例。随后按用户部署指令，于 2026-11-30 14:42（北京时间）完成主程序与引擎成对部署，满足查询预检新增的连接参数。

## 部署结果

- 主程序 `bin/Yearning.exe` 监听 `8000`，引擎 `bin/engine.exe` 监听 `127.0.0.1:13307`；运行文件 SHA256 均与本次已验证构建一致。
- 部署前确认执行中工单为 0，备份元数据库、原程序与配置到 `.tmpgotest/deploy-20261130-143923/`；元数据库备份为 `metadata.sql`，部署证据为 `deployment.json`，启动日志为 `current-*.log`。
- 首次切换遇到 Windows 文件释放延迟后自动恢复旧服务；增加释放等待后重新部署成功。
- 主程序 `/health` 返回正常且引擎连接正常；首页与本次前端产物一致，15 个首页静态资源全部可访问。
- 部署后的引擎通过真实 MySQL、PostgreSQL 各 2 项查询预检：合法 SQL 通过，错误 SQL 被拒绝。启动日志无迁移错误或 panic。
- 配置文件保持原值；原 MongoDB、Redis 测试应用/引擎、Redis、MySQL、PostgreSQL 的 8 个端口均可连接，测试实例和数据保留。

## 明确限制

- 审核必须连接真实数据源；无连接或原生校验失败时明确拒绝。
- 数据库预处理对 DDL 的名称、权限和目录状态检查深度因语句类型而异，不模拟整个工单执行后的状态。新建表后立即引用它的整单可能需要拆开提交。
- 动态 SQL、会话状态变更、过程/函数/触发器/事件正文、MySQL 可执行注释等无法完整静态审核的形态明确拒绝；PostgreSQL Unicode 转义引号需改用普通引号。
- 执行计划行数是估算；执行阶段继续核对真实影响行数。不开启事务时，失败之前已生效的 SQL 可能保留改动。
- 原先未启用的元数据状态模拟规则未在本次扩展。没有使用真实 Doris 实例、SQL TLS 或集群故障切换环境测试。
