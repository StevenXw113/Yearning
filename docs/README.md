# 文档导航

## 使用与部署

| 需要做什么 | 文档 |
| --- | --- |
| 了解项目 | [中文介绍](../README.zh-CN.md) / [English](../README.md) |
| 配置数据源、规则与执行结果 | [用户指南](USER_GUIDE.md) |
| 单机部署（Docker Compose） | [部署指南](DEPLOY_DOCKER.md) · [三服务清单](../deploy/compose.yaml) · [配置模板](../deploy/.env.example) |
| 部署 Linux 二进制与 systemd | [Linux 部署](DEPLOY_LINUX.md) |
| 集群部署（Kubernetes） | [部署指南](DEPLOY_K8S.md) · [K8s 清单](../deploy/k8s) · [内网 NodePort](../deploy/k8s/nodeport.yaml) |
| 配置和处理高危操作审批 | [DBA 特批策略](engine-refactor/dba-approval.md) |
| 本地开发、构建与隔离测试 | [开发指南](DEVELOPMENT.md) / [故障重验](DEVELOPMENT.md#故障重验) |
| 接入企业 SSO | [标准 OIDC](SSO_OIDC.md) · [SDK / HTTP SSO](SSO_HTTP.md) |
| 通过统一平台接入企业微信 | [统一 SSO 与成员授权（方案 B）](SSO_MEMBERS.md) |
| 使用和配置 AI 助手 | [实施说明](assistant-implementation.md) / [知识库与数据源覆盖](assistant-knowledge.md) |

## 开发与接口约定

| 主题 | 维护入口 |
| --- | --- |
| 前端命令、目录与生成契约 | [前端说明](../front/README.md) / [契约生成器](../tools/contracts) |
| 引擎原生审核、执行与能力边界 | [引擎说明](../engine/README.md) |
| SQL 普通规则与字段映射 | [SQL 规则](../engine/RULES.md) |
| 自研规则注册清单 | [生成清单](../engine/SELF_RULES.md)，按生成命令更新 |
| 主程序与引擎的职责、连接和结果契约 | [主程序引擎边界](../src/lib/dbengine/design.md) |
| MongoDB 规则实现 | [MongoDB 规则模块](../engine/internal/mongocheck/README.md) |
| SQL 通用规则实现 | [SQL 通用规则模块](../engine/internal/customrules/README.md) |
| 文档维护与生成规则清单 | [文档维护规范](DOCUMENTATION.md) |
| 安全日志、核心指标和告警接入 | [可观测性](OBSERVABILITY.md) |
| 界面布局与交互约定 | [UI 设计说明](UI_DESIGN.md) |

## 架构与待验证事项

| 主题 | 入口 |
| --- | --- |
| SSO 登录后的权限分配 | [当前授权操作](USER_GUIDE.md#企业账号授权) · [Yearning 人员、权限与变更架构](YEARNING_AUTHORIZATION.md) |
| 未验证问题、验证缺口与待实施状态 | [统一清单](PENDING_VALIDATION.md) |
| 主程序职责、数据源契约与新增源接入 | [引擎架构与专题索引](engine-refactor/README.md) |
| 连接池、并发准入与调度预算 | [并发治理指南](engine-refactor/concurrency-design.md)，持久队列、跨实例共享预算及未知占用对账 |
| HBase 接入与审核 | [查询、变更、管理工单、安全网关与实机验收](engine-refactor/hbase-datasource-design.md) |
