# 跨引擎高危操作 DBA 特批

[用户指南](../USER_GUIDE.md) / [专题索引](README.md) / [待验证清单](../PENDING_VALIDATION.md)。

## 生效策略

下述规则只涉及适用的工单处理路径，不是可分配的权限项。test 数据操作免审，规则命中只提醒。

| 引擎 | 强制特批范围 |
| --- | --- |
| MySQL / PostgreSQL / Doris | DROP DATABASE / SCHEMA / TABLE / VIEW / MATERIALIZED VIEW / SEQUENCE；TRUNCATE（含分区）；分区交换、表替换、DISCARD；RENAME TABLE；ALTER TABLE 等对象的 RENAME TO / AS；删除字段、分区；账号、角色及 GRANT / REVOKE / 默认权限；对象所有权、POLICY、行级安全和触发器权限；实例全局配置；动态 SQL / 存储过程调用 |
| MongoDB | 删除集合、重命名集合、账号权限变更，保留原有硬底线 |
| Redis | 清库、关闭实例、交换 DB；重命名键、COPY REPLACE；账号权限、实例配置、连接管理、模块、集群和主从变更；脚本 / 函数执行与管理；跨实例迁移与恢复 |
| [HBase](hbase-datasource-design.md) | 受控 DML、增量 DDL 和管理工单均须特批，执行前复核审批绑定 |

特批识别独立于规则开关和级别，不能通过关闭开关或降为 observe 绕过。规则页对应高危项固定显示 DBA 特批，历史配置字段继续兼容，读写不强制改写成新的开关值。

## 审核与执行

- `engine/dba` 共用分类器供主应用和引擎使用。SQL 使用词法 token 与语句边界，跳过注释、字符串和引用标识符；Redis 根据命令及子命令判断，不把键名或普通参数误当管理命令。
- 审核返回独立的 `requires_dba_approval` 记录，普通错误保留独立记录；只需特批的工单可以提交，存在普通阻断错误的工单仍不能提交。
- 单笔和批量提交清除客户端传入的特批凭据，服务器识别高危后置 pending。
- 执行抢占和最终执行入口重新识别内容，旧工单漏标时补 pending。未完成或凭据不完整时，在连接执行数据源前拒绝。引擎还会独立校验，不依赖应用端标志。
- 已获特批的 SQL 执行前复检普通规则；Redis 保留 DB 范围、键权限、命令语义和执行边界检查；MongoDB 保留原执行前规则复检。

## 能力边界

特批不会扩大数据库解析和执行器已支持的语法范围。Redis 当前可执行的 RENAME / RENAMENX / COPY REPLACE 经完整特批后仍需通过普通规则；FLUSH、ACL、CONFIG、脚本等未获执行器支持的命令继续拒绝。SQL 原生审核不支持的动态 SQL、会话变更等也继续拒绝，不能用特批跳过语法或语义校验。

普通 DELETE / UPDATE、索引增删及字段重命名继续由现有普通规则审核；它们不因命令名或含有 DROP 字符串就自动升级特批。
