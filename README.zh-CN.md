> **v4.0 开发分支**：元数据库固定 MySQL 8，React 已替换 `front/`，业务仅保留 `/api/v4`。当前完成流程、权限及基础资源管理；SQL 执行、查询会话、AI 与诊断尚待新版接入。以 [4.0 说明](docs/v4/README.md) 和 [开发指南](docs/DEVELOPMENT.md) 为准，以下产品功能及截图包含 3.x 历史能力。

<div align="center">

<h1 style="border-bottom: none">
    <b><a href="https://next.yearning.io">Yearning</a></b><br />
</h1>
</div>

一个强大且本地部署的平台，专为数据库管理员（DBA）和开发人员设计，提供无缝的SQL检测和查询审计。专注于隐私和效率，为 MySQL、PostgreSQL、MongoDB、Redis、Doris 多类数据源提供直观且安全的审计环境。

---
[![OSCS 状态](https://www.oscs1024.com/platform/badge/cookieY/Yearning.svg?size=small)](https://www.murphysec.com/dr/nDuoncnUbuFMdrZsh7)
![平台支持](https://img.shields.io/badge/-x86_x64%20ARM%20Supports%20%E2%86%92-rgb(84,56,255)?style=flat-square&logoColor=white&logo=linux)
[![][github-license-shield]][github-license-link]
![GitHub 顶级语言](https://img.shields.io/github/languages/top/cookieY/Yearning?color=369eff&label=golang&labelColor=black&logo=golang&logoColor=white&style=flat-square)
[![][github-forks-shield]][github-forks-link]
[![][github-stars-shield]][github-stars-link]
[![下载次数](https://img.shields.io/github/downloads/cookieY/Yearning/total?labelColor=black&logo=download&logoColor=white&style=flat-square)](https://github.com/cookieY/Yearning/releases/latest)


[英文](README.md) | 简体中文

## 文档入口

- [文档导航与维护规范](docs/README.md)：使用、开发、部署、规则和历史验收的统一入口。
- [用户指南](docs/USER_GUIDE.md) / [DBA 特批](docs/engine-refactor/dba-approval.md)：连接配置、普通审核级别与高危操作审批。
- [本地开发](docs/DEVELOPMENT.md) / [Docker 部署](docs/DEPLOY_DOCKER.md) / [Linux 部署](docs/DEPLOY_LINUX.md) / [Kubernetes 部署](docs/DEPLOY_K8S.md)。


非 MySQL 旧连接配置需要重新填写。PostgreSQL 的连接 database 与工单 schema 分开配置；MongoDB / Redis 使用各自连接与规则命名空间。详细字段、升级要求及恢复边界见[用户指南](docs/USER_GUIDE.md)。

## ✨ 功能

- **多数据源支持**：支持 MySQL、PostgreSQL、MongoDB、Redis、Doris 的审计与执行，具体变更与查询能力按引擎区分。MySQL 可生成回滚 SQL；MongoDB / Redis 恢复计划仅是人工核对候选，不保证事务性或并发安全恢复。

- **AI 助手**：我们的AI助手提供实时SQL优化建议，提升SQL性能。同时支持文本到SQL的转换，允许用户输入自然语言并接收优化后的SQL语句。
  
- **SQL 审计**：创建具有审批工作流和自动语法检查的SQL审计工单。验证SQL语句的正确性、安全性和合规性。历史记录保留执行结果与影响数量；恢复能力取决于引擎和操作，生成计划不代表数据已经还原。

- **查询审计**：审计用户查询，限制数据源和数据库，并匿名化敏感字段。查询记录被保存以供将来参考。

- **检查规则**：我们的自动语法检查器支持多种检查规则，适用于大多数自动检查场景。

- **隐私保护**：Yearning是一个本地部署的开源解决方案，确保您的数据库和SQL语句的安全。它包括加密机制以保护敏感数据，即使在未经授权的访问情况下也能确保数据安全。

- **RBAC（基于角色的访问控制）**：创建和管理具有特定权限的角色，根据用户角色限制对查询工单、审计功能和其他敏感操作的访问。

## ⚙️ 安装

本仓库版本由主应用、独立审核引擎和前端组成，使用仓库源码构建并按同一版本部署。`conf.toml` 从 `conf.toml.template` 复制，填写元数据库、随机主密钥，并将 `RpcAddr` 与引擎监听地址对齐。

- [Docker 部署](docs/DEPLOY_DOCKER.md)：通过 Compose 构建并启动前端、主应用、引擎和元数据库。
- [Linux 二进制部署](docs/DEPLOY_LINUX.md)：构建前端及两个 Go 程序，使用 systemd 管理。
- [本地开发](docs/DEVELOPMENT.md)：Windows / Linux 开发配置、构建和测试。

仅首次安装时执行数据库初始化。升级前备份元数据库和密钥，按部署指南替换程序并核对健康状态；公开发行镜像不保证包含本仓库当前改动。

## 🤖 AI 助手

我们的AI助手利用大型语言模型提供SQL优化建议和文本到SQL的转换。无论是使用默认还是自定义提示词，AI助手都能通过优化语句和将自然语言输入转换为SQL查询来提升SQL性能。

![文本到SQL](img/text2sql.jpg)

## 🔖 自动SQL检查器

自动SQL检查器根据预定义的规则和语法评估SQL语句。确保语句符合特定的编码标准、最佳实践和安全要求，提供了强大的验证层。

![SQL 审计](img/audit.png)

## 💡 SQL 语法高亮和自动补全

通过SQL语法高亮和自动补全功能提高查询编写效率。这些功能帮助用户在视觉上区分SQL查询的不同部分，如关键字、表名、列名和运算符，使阅读和理解查询结构变得更容易。

![SQL 查询](img/query.png)

## ⏺️ 订单/查询记录

我们的平台支持对用户订单和查询语句的审计。该功能允许您跟踪和记录所有查询操作，包括数据源、数据库和敏感字段的处理，确保查询操作符合规定并提供查询历史的可追溯性。

![订单/查询记录](img/record.png)

通过关注这些关键功能，Yearning提升了用户体验，优化了SQL性能，并确保数据库操作的强大合规性和可追溯性。

## 🛠️ 推荐工具

- [Spug - 开源轻量级自动化运维平台](https://github.com/openspug/spug)

## ☎️ 联系

如有疑问，请通过以下邮箱联系我们：henry@yearning.io

## 📋 许可证

Yearning 采用 AGPL 许可证。详情请参阅 [LICENSE](LICENSE)。

2024 © Henry Yee

---

通过 Yearning，体验流畅、安全且高效的SQL审计和优化方法。


[github-forks-shield]: https://img.shields.io/github/forks/cookieY/Yearning?color=8ae8ff&labelColor=black&style=flat-square
[github-forks-link]: https://github.com/cookieY/Yearning/network/members
[github-stars-link]: https://github.com/cookieY/Yearning/network/stargazers
[github-stars-shield]: https://img.shields.io/github/stars/cookieY/Yearning?color=ffcb47&labelColor=black&style=flat-square
[github-license-link]: https://github.com/cookieY/Yearning/blob/main/LICENSE
[github-license-shield]: https://img.shields.io/badge/AGPL%203.0-white?labelColor=black&style=flat-square
