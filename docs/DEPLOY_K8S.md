# 使用 Kubernetes 部署 Yearning

[部署导航](README.md) · [Docker Compose 部署](DEPLOY_DOCKER.md) · [K8s 清单](../deploy/k8s) · [环境变量模板](../deploy/.env.example)

在 `yearning` 命名空间部署前端、主程序和引擎。默认每个组件一个副本，三个 Service 均为 ClusterIP。内网没有域名时，可单独为前端增加 NodePort。应用只连接已有的平台 MySQL。

| 组件 | 集群内地址 | 探针与用途 |
| --- | --- | --- |
| [前端](../deploy/k8s/frontend.yaml) | `yearning-frontend:80` | `/` 提供页面；所有浏览器请求从这里进入。 |
| [主程序](../deploy/k8s/yearning.yaml) | `yearning:8000` | `/livez` 检查存活，`/readyz` 只放行已就绪的主实例。 |
| [引擎](../deploy/k8s/engine.yaml) | `yearning-engine:13307` | `/healthz` 检查引擎进程；引擎负责连接业务数据源。 |

以下命令在同一 Bash 终端、仓库根目录执行。需要能访问目标集群的 `kubectl`、可拉取镜像的节点和已有的平台连接信息。请确认网络策略允许组件间通信、DNS 解析及所需外部访问。迁入现有环境时先安排旧主程序停机，避免两个环境争用同一把主实例锁。

## 1. 准备同版本镜像

替换仓库地址。使用已提交的目标源码构建；已有镜像时只需设置 `REGISTRY` 和 `TAG`，跳过构建、推送。

```bash
REGISTRY=registry.example.com/team
TAG=$(git rev-parse --short=12 HEAD)
```

```bash
docker build -f docker/frontend.Dockerfile -t "$REGISTRY/yearning-frontend:$TAG" .
docker build -f docker/Dockerfile -t "$REGISTRY/yearning:$TAG" .
docker build -f engine/Dockerfile -t "$REGISTRY/yearning-engine:$TAG" ./engine
docker push "$REGISTRY/yearning-frontend:$TAG"
docker push "$REGISTRY/yearning:$TAG"
docker push "$REGISTRY/yearning-engine:$TAG"
```

将镜像地址写入本地发布目录，保留每个版本的清单。模板里的 `REGISTRY_PATH` 和 `RELEASE_TAG` 不能直接用于部署。

```bash
OUT=".runtime/yearning/$TAG"
mkdir -p "$OUT"
for component in install engine yearning frontend; do
  sed -e "s|REGISTRY_PATH|$REGISTRY|g" -e "s|RELEASE_TAG|$TAG|g" \
    "deploy/k8s/$component.yaml" > "$OUT/$component.yaml"
done
```

确认节点有镜像拉取权限。若需要 `imagePullSecrets`，在第 2 节创建命名空间后为默认 ServiceAccount 配置，或加到四份清单的 `spec.template.spec`，包括首次安装 Job。

## 2. 创建应用配置

确认目标集群。已有 `yearning` 命名空间时跳过创建命令。

```bash
kubectl config current-context
kubectl create namespace yearning
```

使用独立于 Compose 的配置文件。在受限目录填写真实值，采用 `KEY=value`，不加 `export` 或包裹值的引号。

```bash
umask 077
cp -n deploy/.env.example .runtime/yearning/app.env
chmod 600 .runtime/yearning/app.env
vi .runtime/yearning/app.env
```

- `MYSQL_ADDR`、`MYSQL_DB`、`MYSQL_USER`、`MYSQL_PASSWORD`：填写现有平台连接信息，`MYSQL_ADDR` 使用 Pod 可达的 `主机:端口`。
- `SECRET_KEY`、`RPC_TOKEN`：首次安装分别使用 `openssl rand -hex 32` 生成并保存。迁入或升级时保留原主密钥。引擎从同一 Secret 单独读取 `RPC_TOKEN` 作为 `ENGINE_AUTH_TOKEN`。
- 主程序清单指定 `RPC_ADDR=yearning-engine:13307`。需要在线 DDL 时，按[引擎说明](../engine/README.md)将 `ENGINE_OSC_DSN`、`ENGINE_OSC_KEY` 配置到独立 Secret `yearning-engine-options`。

**可选：无域名的内网 SSO。** 如第 5 节使用 `192.168.2.100:30080`，将 `app.env` 中的 `SSO_ENABLE`、`SSO_ALLOW_HTTP` 设为 `true`，`SSO_REDIRECT_URI` 设为 `http://192.168.2.100:30080/sso/callback`。按[企业平台 SSO 指南](SSO_HTTP.md)填写其余 `SSO_*` 值，登记该回调和登出地址 `http://192.168.2.100:30080/sso/backchannel-logout`。替换为浏览器和平台均可访问的固定内网 IP。HTTP 仅用于平台允许的受控联调。标准 OIDC 见 [OIDC 指南](SSO_OIDC.md)。

确认当前命名空间中没有需要保留的同名 Secret，再导入应用配置：

```bash
kubectl -n yearning create secret generic yearning-secrets \
  --from-env-file=.runtime/yearning/app.env --dry-run=client -o yaml |
  kubectl apply --server-side -f -
```

## 3. 首次初始化 Yearning

**仅首次安装到空平台库时**执行[初始化 Job](../deploy/k8s/install.yaml)。已有 Yearning 数据的环境直接进入第 4 节。请逐份应用清单，避免在升级时重新提交 Job 或意外开放 NodePort。

```bash
kubectl create -f "$OUT/install.yaml"
kubectl -n yearning wait --for=condition=complete job/yearning-install --timeout=600s
kubectl -n yearning logs job/yearning-install
```

确认 Job 完成且日志显示初始化成功再继续。失败时查看 Job 事件和日志，先确认原因及已完成的步骤，避免重复初始化。

## 4. 发布应用

按引擎、主程序、前端的顺序发布。每一步就绪后再进行下一步。主程序和引擎使用 `Recreate`，请预留维护窗口。如需主备模式，先按第 5.1 节调整清单和就绪检查。

```bash
kubectl apply -f "$OUT/engine.yaml"
kubectl -n yearning rollout status deployment/yearning-engine --timeout=300s
kubectl apply -f "$OUT/yearning.yaml"
kubectl -n yearning rollout status deployment/yearning --timeout=300s
kubectl apply -f "$OUT/frontend.yaml"
kubectl -n yearning rollout status deployment/yearning-frontend --timeout=300s
kubectl -n yearning get pods,svc -o wide
```

## 5. 选择访问入口

| 使用方式 | 操作 | 浏览器地址 |
| --- | --- | --- |
| 内网 IP，无域名 | 确认 `30080` 可用且网络允许访问，执行 `kubectl apply -f deploy/k8s/nodeport.yaml` | `http://<节点内网IP>:30080/` |
| 仅本机临时查看 | 保持 `kubectl -n yearning port-forward svc/yearning-frontend 8080:80` 运行 | `http://127.0.0.1:8080/` |
| 已有 HTTPS 入口 | 将 `/` 原路径转发到 `yearning-frontend:80`，支持 WebSocket 升级并关闭 SSE 缓冲 | 已配置的 HTTPS 地址 |

[NodePort 清单](../deploy/k8s/nodeport.yaml)只暴露前端。临时端口转发不能作为平台登出通知地址。使用 HTTPS 时关闭 `SSO_ALLOW_HTTP`，同步更新平台白名单和 `SSO_REDIRECT_URI`。

### 5.1 可选：单主多备自动接管

默认保留主程序一个副本。需要备用实例时，在发布前将 `$OUT/yearning.yaml` 中 **Deployment** 的 `spec.replicas` 改为 `2`，并在主程序容器已有的 `env` 数组中追加 `- {name: YEARNING_STANDBY, value: "true"}`。保留原 `RPC_ADDR`、`Recreate` 策略、探针和 60 秒停机宽限。将副本调度到不同节点。

所有主程序副本使用同一版本、配置和密钥，直连同一可写服务端，保持锁会话。锁名为 `yearning_primary_instance`，同一服务端的不同库也会竞争。发生网络分区时先隔离旧主进程和旧写节点。引擎多副本另需[共享资源预算](engine-refactor/concurrency-design.md)。

备机存活但不就绪。此模式跳过第 4 节主程序的 `rollout status`，改为核对两个 Pod 均在运行且只有一个就绪端点。切换时 SSO 用户需重新登录；执行结果未知的工单要先核对，不能自动重放。真实故障演练范围见[待验证清单](PENDING_VALIDATION.md)。

```bash
kubectl -n yearning get pods -l app=yearning -o wide
kubectl -n yearning get endpointslice -l kubernetes.io/service-name=yearning -o yaml
```

## 6. 核对与排障

以 NodePort 为例，替换 `BASE` 为实际入口。在可信网络检查探针；若入口限制了探针访问，改用第 5 节的本机转发。

```bash
BASE=http://192.168.2.100:30080
curl -fsS "$BASE/readyz"
curl -fsS "$BASE/health"
curl -fsS "$BASE/sso/state"
kubectl -n yearning logs -l app=yearning --prefix --tail=100
kubectl -n yearning logs deployment/yearning-engine --tail=100
```

首次登录使用 `admin` / `Yearning_admin`，立即修改密码。确认首页、静态资源和查询页可用，检查 `/health` 中 `engine.ok`，再用已授权数据源执行一次只读查询。启用 SSO 后检查登录回跳、主动退出和平台强制下线。

| 现象 | 检查方向 |
| --- | --- |
| `ImagePullBackOff` | 查看 `kubectl -n yearning describe pod <Pod名>`，核对镜像标签、架构和拉取凭据。 |
| 主程序未就绪 | 查启动日志及旧主实例锁；核对 `yearning-secrets` 和平台网络。 |
| 前端 502 | 检查 `yearning` Service 的就绪端点。若重建过该 Service，重启前端使 Nginx 重新解析地址。 |
| 认证或查询失败 | 检查入口是否保留请求路径、Cookie、WebSocket 子协议头，主程序与引擎的共享令牌是否一致。 |

## 7. 修改配置、升级和回退

仅修改 SSO 等主程序配置时，更新本地 `app.env` 后替换 Secret 并重启主程序。若使用外部密钥管理系统，按该系统的流程更新。更换 `RPC_TOKEN` 时必须在维护窗口同步重启引擎与主程序。

```bash
kubectl -n yearning create secret generic yearning-secrets \
  --from-env-file=.runtime/yearning/app.env --dry-run=client -o yaml |
  kubectl apply --server-side -f -
kubectl -n yearning rollout restart deployment/yearning
```

版本升级前保留原发布目录、配置、密钥和可恢复备份。按第 1 节生成新版清单，并带入已采用的副本、资源与拉取配置。暂停新变更，等工单和在线 DDL 结束后停止主程序：

```bash
kubectl -n yearning scale deployment/yearning --replicas=0
kubectl -n yearning wait --for=delete pod -l app=yearning --timeout=180s
```

确认旧主程序已退出，按第 4 节发布、按第 6 节核对。回退时确认旧版兼容当前应用表结构和队列，恢复匹配的配置，将 `OUT` 指向上版发布目录，按相同停机和发布顺序执行。升级和回退均跳过初始化 Job。
