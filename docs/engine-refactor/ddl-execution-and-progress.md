# DDL 执行方式与进度

DDL 工单默认使用数据源原生执行。MySQL 的普通工单和批量子工单可通过「DDL 方式」明确选择 `gh-ost`，该选择保存在 `ddl_method` 字段中，审批人可在详情查看。界面通过公共引擎能力目录决定是否展示选项。PostgreSQL、Doris、MongoDB、Redis 使用各自的原生执行通道。

gh-ost v1.1.11 作为 Go 库运行在 Yearning 后端进程内，无需外部可执行文件或 Perl，旧 `[General].GhOstPath` 配置被忽略。只接受单条、单表的 `ALTER TABLE`，保留列及索引定义的安全限制，不接受带字面量、表达式、注释的定义。提交时校验语句适用性；执行前再次校验并调用公共审核接口。条件不符或审核失败直接拒绝。数据库权限、binlog 等运行条件由 gh-ost 实际检查。

`OscMinRows` 及按估算行数选择执行方式的代码已移除。旧工单新增字段的默认值为 `native`；升级前应等待在途变更结束，并从自定义配置中移除 `OscMinRows`。

所有变更工单统一使用「执行进度」页签和 `/audit/order/progress` WebSocket，返回持久化的工单状态、执行方式及 gh-ost 的数值进度。普通执行等待数据源返回结果，不推算百分比；gh-ost 的 `Copy` 百分比仅表示数据复制阶段，最终完成以工单状态为准。具体语句结果与错误仍在「结果」页签查看。进度接口沿用工单查看权限，并在每次读取时复核。

通过容器端口映射或 SSH 转发连接 MySQL 时，连接端口可能与服务端 `@@port` 不同。确认目标实例后，在 `[General].GhOstArgs` 显式配置 `--skip-port-validation`；默认继续保留 gh-ost 的端口校验。该选项不改变数据源地址、认证或 TLS 校验。

凭据及 TLS 证书直接传入内存，不写临时 INI/PEM 文件；不启用 gh-ost TCP/Unix 控制监听、外部 hooks 或 CLI 全局参数解析。每个工单使用独立迁移上下文、复制客户端 ID 和 TLS 注册命名空间。「中止」取消对应上下文，等待迁移协程停止后再收尾；在途数据库操作可能需要等待网络或锁超时。进度只保存数值白名单，库日志不直接进入系统日志或页面。

迁移派发前先保存执行证据。只有迁移正常返回、确认切表完成且结果落库成功，才标记成功。失败、中止、后端重启或结果不确定时仍禁止自动重试，需 DBA 核对原表、临时表和审计记录。内嵌模式与后端共用进程，重启前需等待迁移结束；不能依靠独立子进程隔离故障。

Embedded source and patches: [adapter notes](../../internal/third_party/gh-ost/README.yearning.md). Real embedded migration, mutual TLS, platform workflow and branding acceptance passed on 2026-12-07; see [the validation report](embedded-ghost-brand-validation-2026-12-07.md) for environment boundaries and results. The [2026-12-06 report](gh-ost-live-validation-2026-12-06.md) remains historical evidence for the earlier subprocess implementation.
