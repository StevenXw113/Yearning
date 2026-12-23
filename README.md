# Yearning

English · [简体中文](README.zh-CN.md) · [Documentation in Chinese](docs/README.md)

Yearning is a self-hosted platform for database change approvals and query auditing. Developers can request query access, submit changes and track execution. Reviewers and DBAs can inspect rule findings, approve high-risk operations and trace results.

## How a change runs

1. The **web client** shows the operations available for each data source. Supported syntax, topologies and recovery options vary across MySQL, PostgreSQL, MongoDB, Redis and Doris. See the [user guide](docs/USER_GUIDE.md). The [HBase adapter](docs/engine-refactor/hbase-datasource-design.md) is off by default. Read, DML, additive DDL and administration use separate gateways. Production mode requires mTLS, Kerberos and a distributed cluster.
2. The **Yearning server** checks permissions and approvals and stores orders, the execution queue and audit evidence in the platform MySQL database. High-risk operations require DBA approval in addition to normal rules and workflow checks.
3. The **standalone engine** connects to business databases for metadata, review, queries and changes. The server rechecks each order before dispatch. It does not automatically replay writes with uncertain outcomes. Verify the target database first. A recovery plan is not a completed rollback.

The [AI assistant](docs/assistant-implementation.md) answers platform questions from a local knowledge base. A configured model provider can help produce constrained drafts and optimization suggestions. The assistant never runs statements automatically. Submitted changes require manual approval and execution.

## Deployment and development

Build the web client, server and engine from the same revision. Provision the platform MySQL database, retain a stable random `SecretKey` and match the engine endpoint and authentication settings. Run `install` only on first setup with an empty database. Back up the database and keys before upgrades. The server holding the primary lock applies schema updates at startup.

- [Docker Compose](docs/DEPLOY_DOCKER.md) · [Linux / systemd](docs/DEPLOY_LINUX.md) · [Kubernetes](docs/DEPLOY_K8S.md)
- [Architecture](docs/engine-refactor/README.md) · [Local development and testing](docs/DEVELOPMENT.md) · [Observability](docs/OBSERVABILITY.md) · [OIDC](docs/SSO_OIDC.md)

The server defaults to a single instance. Optional standby mode allows only the lock holder to serve business traffic. It is not active-active. See [pending validation](docs/PENDING_VALIDATION.md) for the remaining live failover checks.

## License

[AGPL](LICENSE) · 2024 © Henry Yee
