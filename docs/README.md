# 文档导航

适用范围：当前仓库源码。更新日期：2026-12-04。

`v4.0` 当前入口为 [新版流程与权限说明](v4/README.md) 和 [开发与部署命令](DEVELOPMENT.md)：MySQL 8、单份 React、单套 `/api/v4`。以下 3.x 用户及部署资料已标记历史状态，不适用于恢复旧接口。

根目录 README 负责项目介绍；操作步骤和接口约定分别由下表中的文档维护。历史方案及验收报告记录当时事实，不作为当前部署说明。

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

## 开发与接口约定

| 主题 | 维护入口 |
| --- | --- |
| 前端命令、目录与联调 | [前端说明](../front/README.md) |
| 4.0 流程、权限模型与 React 工作台 | [4.0 开发与接口说明](v4/README.md) / [阶段计划](v4/PLAN.md) |
| 引擎原生审核、执行与能力边界 | [引擎说明](../engine/README.md) |
| SQL 普通规则与字段映射 | [SQL 规则](../engine/RULES.md) |
| 自研规则注册清单 | [生成清单](../engine/SELF_RULES.md)，按生成命令更新 |
| 主程序与引擎的职责、连接和结果契约 | [主程序引擎边界](../src/lib/dbengine/design.md) |
| MongoDB 规则实现 | [MongoDB 规则模块](../engine/internal/mongocheck/README.md) |
| SQL 通用规则实现 | [SQL 通用规则模块](../engine/internal/customrules/README.md) |
| 文档命名、状态、示例和验证要求 | [文档维护规范](DOCUMENTATION.md) |
| 安全日志、核心指标和告警接入 | [可观测性](OBSERVABILITY.md) |

## 方案与验收记录

[2026-12-04 安全审查与测试报告](engine-refactor/security-review-2026-12-04.md) 记录授权、注入、日志与指标修复，三轮测试结果，以及未解决风险和部署阻塞。

[查询与 SQL 变更并发治理](engine-refactor/concurrency-design.md) 为待确认的设计草案，记录当前缺口、建议预算和压测验收，尚未实施。

[引擎重构与验收索引](engine-refactor/README.md) 汇总原生 SQL、PostgreSQL、MongoDB、Redis、批量工单及 DBA 特批的方案、报告、真实测试证据和适用边界。

最近一次跨引擎高危审批验收见 [2026-12-01 真实数据源报告](engine-refactor/dba-functional-2026-12-01.md)：MySQL、PostgreSQL、MongoDB、Redis 107/107 通过；Doris 无真实实例，仅验证分类和执行前拦截。该结果属于报告记录的代码与环境，不代表之后的版本自动通过。

## 阅读约定

- 当前能力以现行指南、源码及对应测试为准；发现差异应同步修正文档与实现。
- 历史记录中的进程、路径、数量和部署状态只对应当次环境；不能当成可直接复用的部署配置。
- 数据库语法通过、普通规则通过、普通流程审批和 DBA 特批分别校验。特批不豁免普通 error，也不启用执行器尚未支持的命令。
- 测试凭据、真实配置和本机 `.tmpgotest/` 产物不属于公开文档；报告只保留脱敏证据位置。
