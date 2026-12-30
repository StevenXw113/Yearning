# 工单对象面板

[专题索引](README.md)。

单工单和项目工单共用对象面板、审核结果和执行计划组件。编辑器始终显示，对象面板支持折叠、拖动高度、按需加载和刷新；切换数据源、库或对象时取消旧请求，并清理旧结果。

## 引擎能力

| 引擎 | 对象信息 | 执行计划 |
| --- | --- | --- |
| MySQL | 字段、索引、建表语句、约束、概况 | EXPLAIN |
| PostgreSQL | 字段、索引、目录生成的对象定义、约束、概况 | EXPLAIN (FORMAT JSON) |
| Doris | 字段、索引、建表语句、分区与分桶、属性 | EXPLAIN |
| MongoDB | 抽样字段、索引、集合选项、概况 | 无 |
| Redis | 键类型、TTL、长度、值预览 | 无 |

[HBase](hbase-datasource-design.md) 变更只通过受控 JSON 工单提交，不在对象面板执行；查询树提供 RowKey 和列族结构查看，且需要网关具备描述符访问权限。

前端按[公共能力目录](../../engine/api/engines.go)的 `object_tabs` 和 `explain` 展示入口。主程序校验权限并转发 `InspectObject`，由独立引擎处理各数据源方言；对象详情统一由 `PUT /api/fetch/object` 返回。普通元数据沿用数据源权限检查，执行计划和 Redis 值预览沿用查询权限、查询审批及审计记录。

## 边界

- 执行计划仅接受单条 SELECT / WITH 查询，经过公共查询保护，使用只读会话，不使用 ANALYZE。前置审核传递保存的数据源连接、身份和 TLS，继承请求的取消与超时。
- Redis 预览通过已有命令查询路径执行，保留脱敏和结果预算，最多 100 行、256 KiB。字符串每次最多 4096 字节；集合和流使用游标，列表使用偏移量。
- 元数据查询最多返回 500 行，面板提示截断；空对象、连接失败和无权限均在当前面板显示。
- PostgreSQL 对象定义由系统目录生成，适合查看列、约束和索引，不作为完整备份或迁移脚本。高级序列参数、继承关系、分区挂载信息及注释等不保证完整重建。
- MongoDB 字段来自有限抽样，不代表集合的完整固定结构。MySQL / PostgreSQL 概况中的行数为估算值。

## 验证入口

前端交互回归见 `front/src/components/objectInspector/__tests__/workspace.test.ts`。`TestMySQLObjectWorkspaceLive` 与 `TestOtherObjectWorkspacesLive` 仅使用显式配置的隔离夹具。PostgreSQL 元数据授权可用 `TestPostgreSQLMetadataAuthorization` 离线验证；`TestPostgreSQLFunctionalLive` 仍依赖已下线的密码登录接口，暂不能用于实库验收。
