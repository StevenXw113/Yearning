> **v4.0 development branch:** metadata stays on MySQL 8; React replaces `front/` and business endpoints use `/api/v4` only. Flow, permission and resource management are implemented. Execution, query sessions, AI and diagnostics still need integration. See [v4 documentation](docs/v4/README.md) and [development](docs/DEVELOPMENT.md). Product features and screenshots below include historical 3.x behavior.

<div align="center">

<h1 style="border-bottom: none">
    <b><a href="https://next.yearning.io">Yearning</a></b><br />
</h1>
</div>

 A robust, locally deployed platform designed for seamless SQL detection and query auditing, tailored specifically for DBAs and developers. Focused on privacy and efficiency, it provides an intuitive and secure environment for database auditing across MySQL, PostgreSQL, MongoDB, Redis and Doris.

---
[![OSCS Status](https://www.oscs1024.com/platform/badge/cookieY/Yearning.svg?size=small)](https://www.murphysec.com/dr/nDuoncnUbuFMdrZsh7)
![Platform Support](https://img.shields.io/badge/-x86_x64%20ARM%20Supports%20%E2%86%92-rgb(84,56,255)?style=flat-square&logoColor=white&logo=linux)
[![][github-license-shield]][github-license-link]
![GitHub top language](https://img.shields.io/github/languages/top/cookieY/Yearning?color=369eff&label=golang&labelColor=black&logo=golang&logoColor=white&style=flat-square)
[![][github-forks-shield]][github-forks-link]
[![][github-stars-shield]][github-stars-link]
[![Downloads](https://img.shields.io/github/downloads/cookieY/Yearning/total?labelColor=black&logo=download&logoColor=white&style=flat-square)](https://github.com/cookieY/Yearning/releases/latest)

English | [简体中文](README.zh-CN.md)

## Documentation

- [Documentation index and maintenance conventions](docs/README.md): local guides, module contracts and historical acceptance reports (Chinese).
- [User guide](docs/USER_GUIDE.md) / [DBA approval policy](docs/engine-refactor/dba-approval.md): connection setup, ordinary rule levels and mandatory approval for high-risk operations.
- [Development](docs/DEVELOPMENT.md) / [Docker deployment](docs/DEPLOY_DOCKER.md) / [Linux deployment](docs/DEPLOY_LINUX.md) / [Kubernetes deployment](docs/DEPLOY_K8S.md).


## ✨ Features

- **Multi-Engine Support**: Audit and execute across MySQL, PostgreSQL, MongoDB, Redis and Doris, with engine-specific change and query capabilities. MySQL can generate rollback SQL; MongoDB/Redis recovery plans are candidates for manual review and do not guarantee transactional or concurrency-safe restoration.

- **AI Assistant**: Our AI assistant offers real-time SQL optimization suggestions, enhancing SQL performance. It also supports text-to-SQL conversion, allowing users to input natural language and receive optimized SQL statements.
  
- **SQL Audit**: Create SQL audit tickets with approval workflows and automated syntax checks. Validate SQL statements for correctness, security, and compliance. Execution history records outcomes and affected quantities. Recovery support depends on the engine and operation; a generated plan does not mean data has been restored.

- **Query Audit**: Audit user queries, restrict data sources and databases, and anonymize sensitive fields. Query records are saved for future reference.

- **Check Rules**: Our automated syntax checker supports a wide range of check rules, suitable for most automatic checking scenarios.

- **Privacy Focused**: Yearning is a locally deployable, open-source solution that ensures the security of your database and SQL statements. It includes encryption mechanisms to protect sensitive data, ensuring it remains secure even if unauthorized access occurs.

- **RBAC (Role-Based Access Control)**: Create and manage roles with specific permissions, restricting access to query work orders, auditing functions, and other sensitive operations based on user roles.

## ⚙️ Installation

This repository contains the application, a separate audit engine and the frontend. Build and deploy matching versions from this source tree. Copy `conf.toml.template` to `conf.toml`, configure the metadata database and a random secret key, and align `RpcAddr` with the engine listener.

- [Docker deployment](docs/DEPLOY_DOCKER.md): build the frontend, application, engine and metadata database with Compose.
- [Linux binary deployment](docs/DEPLOY_LINUX.md): build the frontend and both Go programs, then manage the services with systemd.
- [Local development](docs/DEVELOPMENT.md): configuration, build and tests for Windows and Linux.

Initialize the database only on first installation. Back up metadata and secret keys before upgrades and verify service health after replacing programs. Public release images may not include the changes in this repository.

For PostgreSQL database/schema configuration, MongoDB/Redis connection namespaces and recovery limitations, see the [user guide](docs/USER_GUIDE.md).

## 🤖 AI Assistance

Our AI Assistant leverages a large language model to provide SQL optimization suggestions and text-to-SQL conversion. Whether using default or custom prompts, the AI Assistant enhances SQL performance by optimizing statements and converting natural language inputs into SQL queries.

![Text to SQL](img/text2sql.jpg)

## 🔖 Automatic SQL Checker

The automatic SQL checker evaluates SQL statements against predefined rules and syntax. It ensures that statements adhere to specific coding standards, best practices, and security requirements, providing a robust layer of validation.

![SQL Audit](img/audit.png)

## 💡 SQL Syntax Highlighting and Auto-completion

Enhance your query writing efficiency with SQL syntax highlighting and auto-completion. These features help users visually distinguish different components of a SQL query, such as keywords, table names, column names, and operators, making it easier to read and understand the query structure.

![SQL Query](img/query.png)

## ⏺️ Order/Query Record

Our platform supports the auditing of user order and query statements. This feature allows you to track and record all query operations, including data sources, databases, and the handling of sensitive fields, ensuring compliance with regulations and providing traceability for query history.

![Order/Query Record](img/record.png)

By focusing on these key features, Yearning enhances user experience, optimizes SQL performance, and ensures robust compliance and traceability in database operations.

## 🛠️ Recommended Tools

- [Spug - Open Source Lightweight Automation Operations Platform](https://github.com/openspug/spug)

## ☎️ Contact

For inquiries, please email us at: henry@yearning.io

## 📋 License

Yearning is licensed under the AGPL license. See [LICENSE](LICENSE) for details.

2024 © Henry Yee

---

With Yearning, experience a streamlined, secure, and efficient approach to SQL auditing and optimization.


[github-forks-shield]: https://img.shields.io/github/forks/cookieY/Yearning?color=8ae8ff&labelColor=black&style=flat-square
[github-forks-link]: https://github.com/cookieY/Yearning/network/members
[github-stars-link]: https://github.com/cookieY/Yearning/network/stargazers
[github-stars-shield]: https://img.shields.io/github/stars/cookieY/Yearning?color=ffcb47&labelColor=black&style=flat-square
[github-license-link]: https://github.com/cookieY/Yearning/blob/main/LICENSE
[github-license-shield]: https://img.shields.io/badge/AGPL%203.0-white?labelColor=black&style=flat-square
