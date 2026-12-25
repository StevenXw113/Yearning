# Yearning 容器部署

应用部署使用 [`deploy/`](../deploy) 下的三组件清单。本目录提供构建镜像所需的 Dockerfile、主程序默认配置和 [Echo 前端配置](../web/web.toml.template)。

| 场景 | 指南与文件 |
| --- | --- |
| 单台服务器 | [Docker Compose 部署](../docs/DEPLOY_DOCKER.md) · [compose.yaml](../deploy/compose.yaml) |
| Kubernetes 集群 | [K8s 部署](../docs/DEPLOY_K8S.md) · [工作负载和 Service](../deploy/k8s) |
| 企业登录 | [内网 IP 与 HTTP 回调](../docs/SSO_HTTP.md) · [标准 OIDC](../docs/SSO_OIDC.md) |

从仓库根目录进入 `deploy/` 执行 Compose 命令。首次安装和升级使用不同步骤，详见对应指南。
