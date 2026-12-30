# Yearning 容器部署

本目录只保留 [API 镜像](Dockerfile)、[启动脚本](docker-entrypoint.sh)、[默认配置](conf.toml)和 [Echo Web 镜像](frontend.Dockerfile)。[引擎镜像](../engine/Dockerfile)使用独立构建目录。

| 场景 | 指南与文件 |
| --- | --- |
| 单台服务器 | [Docker Compose 部署](../docs/DEPLOY_DOCKER.md) · [compose.yaml](../deploy/compose.yaml) |
| Kubernetes 集群 | [K8s 部署](../docs/DEPLOY_K8S.md) · [工作负载和 Service](../deploy/k8s) |
| 企业登录 | [标准 OIDC](../docs/SSO_OIDC.md) · [SDK / HTTP SSO](../docs/SSO_HTTP.md) |

从仓库根目录进入 `deploy/`，使用[环境变量模板](../deploy/.env.example)和已有的 MySQL 平台库。旧四服务部署切换前，先备份并确认原平台库可用，沿用原 `SECRET_KEY`。
