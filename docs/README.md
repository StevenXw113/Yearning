# 文档导航

适用范围：当前仓库源码。整理日期：2026-12-10。

根目录 README 负责项目介绍；操作步骤、接口约定和设计分别由下表中的文档维护。已完成的独立验收报告及结果附件已清理，未关闭事项统一见[待验证问题与待实施事项](PENDING_VALIDATION.md)。

## 使用与部署

| 需要做什么 | 文档 |
| --- | --- |
| 了解项目 | [中文介绍](../README.zh-CN.md) / [English](../README.md) |
| 配置数据源、规则与执行结果 | [用户指南](USER_GUIDE.md) |
| 本地开发、构建、测试及维护工具 | [开发指南](DEVELOPMENT.md) |
| 部署 Docker 四容器环境 | [Docker 部署](DEPLOY_DOCKER.md) / [命令速查](../docker/README.md) |
| 部署 Linux 二进制与 systemd | [Linux 部署](DEPLOY_LINUX.md) |
| 部署 Kubernetes 工作负载 | [Kubernetes 部署](DEPLOY_K8S.md)，含镜像、初始化、探针及升级回退 |
| 配置和处理高危操作审批 | [DBA 特批策略](engine-refactor/dba-approval.md) |
| 维护开发数据源与 SSH 隧道 | [开发环境数据源](DEVELOPMENT_SOURCES.md)，仅适用于文中指定的开发环境 |
| 接入企业 SSO | [OIDC 配置](SSO_OIDC.md) |
| 使用和配置 AI 助手 | [实施说明](assistant-implementation.md) / [知识库与数据源覆盖](assistant-knowledge.md) |

## 开发与接口约定

| 主题 | 维护入口 |
| --- | --- |
| 前端命令、目录与联调 | [前端说明](../front/README.md) |
| 引擎原生审核、执行与能力边界 | [引擎说明](../engine/README.md) |
| SQL 普通规则与字段映射 | [SQL 规则](../engine/RULES.md) |
| 自研规则注册清单 | [生成清单](../engine/SELF_RULES.md)，按生成命令更新 |
| 主程序与引擎的职责、连接和结果契约 | [主程序引擎边界](../src/lib/dbengine/design.md) |
| MongoDB 规则实现 | [MongoDB 规则模块](../engine/internal/mongocheck/README.md) |
| SQL 通用规则实现 | [SQL 通用规则模块](../engine/internal/customrules/README.md) |
| 文档命名、状态、示例和验证要求 | [文档维护规范](DOCUMENTATION.md) |
| 安全日志、核心指标和告警接入 | [可观测性](OBSERVABILITY.md) |
| 界面布局与交互约定 | [UI 设计说明](UI_DESIGN.md) |

## 设计与待验证事项

| 主题 | 入口 |
| --- | --- |
| 未验证问题、验证缺口与待实施状态 | [统一清单](PENDING_VALIDATION.md) |
| 主程序职责、五源契约与新增源接入 | [引擎架构与专题索引](engine-refactor/README.md) |
| HBase Thrift2、只读与受控写入分期 | [HBase 接入设计](engine-refactor/hbase-datasource-design.md)，待实施 |
| 连接池、并发准入与调度预算 | [并发治理指南](engine-refactor/concurrency-design.md)，持久队列、跨实例共享预算及未知占用对账 |

## 阅读约定

- 当前能力以现行指南、源码及对应测试为准；发现差异应同步修正文档与实现。
- 环境专用说明中的进程、路径和端口只适用于指定环境；通用部署按部署指南配置。
- 数据库语法通过、普通规则通过、普通流程审批和 DBA 特批分别校验。特批不豁免普通 error，也不启用执行器尚未支持的命令。
- 测试凭据、真实配置和本机 `.runtime/` 配置不属于公开文档；待验证清单只保留必要的脱敏信息。
