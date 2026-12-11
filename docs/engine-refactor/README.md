# 引擎架构与专题指南

更新日期：2026-12-10。[返回文档导航](../README.md)。本目录维护现行职责、接口和设计；未验证问题及待实施状态统一见[待验证清单](../PENDING_VALIDATION.md)。

| 文档 | 内容 |
| --- | --- |
| [职责划分与新数据源接入](engine-ownership-implementation.md) | 主程序编排流程，引擎独占业务数据源操作，五种源共用契约 |
| [公共契约](../../src/lib/dbengine/design.md) | Source、Read、Check、Exec、OSC 的职责和错误语义 |
| [DBA 特批](dba-approval.md) | 高危操作的审批及执行门禁 |
| [DDL 与执行进度](ddl-execution-and-progress.md) | 原生变更、远程 gh-ost、进度及防重放 |
| [SQL 示例修订](sql-example-revision.md) | DBA 修订及重新审批规则 |
| [对象工作区](object-workspace.md) | 对象浏览与受限预览 |
| [规则和 PostgreSQL 参数](rule-completion-and-postgres-parameters.md) | 规则目录及资源预算参数 |

设计参考：[HBase 接入](hbase-datasource-design.md)，尚未实施；[并发治理](concurrency-design.md)说明持久执行队列、跨引擎实例共享预算、取消及未知占用对账，未完成事项见统一清单。
