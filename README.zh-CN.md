# Yearning

简体中文 · [English](README.md) · [文档导航](docs/README.md)

Yearning 是可自托管的数据库变更审批与查询审计平台。开发者可以申请查询、提交变更并跟踪执行结果；审批人和 DBA 可以查看规则命中、复核高危操作并追溯执行记录。

## 一次变更如何执行

1. **前端**根据数据源能力展示可用的查询、对象和变更入口。MySQL、PostgreSQL、MongoDB、Redis、Doris 的语法、拓扑与恢复能力不同，详见[用户指南](docs/USER_GUIDE.md)。[HBase](docs/engine-refactor/hbase-datasource-design.md) 按查询、DML、增量 DDL 和管理隔离网关，默认关闭。生产模式强制 mTLS、Kerberos 和分布式集群。
2. **Yearning 主程序**校验权限和审批流程，把工单、执行队列及审计证据写入平台 MySQL。需要 DBA 特批的操作还须通过普通规则与流程审批。
3. **独立引擎**连接业务数据源，读取元数据、审核语句、执行查询和变更。主程序在派发前复核工单；执行结果不确定时不自动重放，须先核对目标库。恢复候选不等于已经回滚。

[AI 助手](docs/assistant-implementation.md)使用本地知识库回答平台问题。配置模型服务后可生成受控草稿或提供优化建议。助手不自动执行语句；确认变更草稿后仍须人工审批和执行。

## 部署与开发

使用同一版本的前端、主程序和引擎。将已有平台连接信息填入[环境变量模板](deploy/.env.example)，升级时沿用原 `SECRET_KEY`。内网可通过服务器 IP 和端口访问前端。

- [Docker Compose 单机部署](docs/DEPLOY_DOCKER.md) · [Kubernetes 集群部署](docs/DEPLOY_K8S.md) · [Linux / systemd](docs/DEPLOY_LINUX.md)
- [架构与调用关系](docs/engine-refactor/README.md) · [本地开发与测试](docs/DEVELOPMENT.md) · [可观测性](docs/OBSERVABILITY.md) · [OIDC 登录](docs/SSO_OIDC.md) · [企业平台 SSO 登录](docs/SSO_HTTP.md)

主程序默认单实例。可选单主多备模式只允许持锁主实例接收业务流量，不支持多主写入。真实环境切换的验证范围见[待验证清单](docs/PENDING_VALIDATION.md)。

## 许可证

[AGPL](LICENSE) · 2024 © Henry Yee
