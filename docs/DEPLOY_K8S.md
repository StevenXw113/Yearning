# Kubernetes 部署

默认在 `yearning` 命名空间运行三个单副本服务：`yearning-frontend:443`（Echo Web）、`yearning:8000`（API）、`yearning-engine:13307`（引擎）。仅对内网开放 Web。下文以 HTTPS NodePort 为例，在仓库根目录的同一 Bash 终端执行。

## 1. 准备镜像与清单

确认集群、镜像仓库和版本。已有同版本镜像时直接指定 `REGISTRY`、`TAG`，跳过构建和推送。

```bash
kubectl config current-context
REGISTRY=registry.example.com/team
TAG=$(git rev-parse --short=12 HEAD)
```

```bash
docker build -f docker/frontend.Dockerfile -t "$REGISTRY/yearning-frontend:$TAG" .
docker build -f docker/Dockerfile -t "$REGISTRY/yearning:$TAG" .
docker build -f engine/Dockerfile -t "$REGISTRY/yearning-engine:$TAG" ./engine
for image in yearning-frontend yearning yearning-engine; do
  docker push "$REGISTRY/$image:$TAG" || break
done
```

确认三个镜像均已推送，再按版本保存[清单](../deploy/k8s)，确保节点能拉取镜像，私有仓库的拉取凭据也须覆盖安装 Job。

```bash
umask 077
OUT=".runtime/yearning/$TAG"
mkdir -p "$OUT"
for component in install engine yearning frontend; do
  sed -e "s|REGISTRY_PATH|$REGISTRY|g" -e "s|RELEASE_TAG|$TAG|g" \
    "deploy/k8s/$component.yaml" > "$OUT/$component.yaml"
done
```

## 2. 配置 HTTPS 和登录

对外端口在 [nodeport.yaml](../deploy/k8s/nodeport.yaml) 的 `nodePort` 配置，须同步 `BASE`、管理员来源、企业登录回调和退出地址。可在集群外按 [Linux 自签步骤](DEPLOY_LINUX.md#6-echo-web) 用 `-init-cert` 为入口 IP 签发 1～10 年证书，再将下方 `--cert`、`--key` 改为实际路径。所有副本共用同一份 Secret，不在 Pod 内签发。

以下创建命令仅用于新环境。使用实际入口 IP 和匹配的 IP SAN 证书，确保终端和 SSO 信任签发链。使用内网四层负载均衡时，将 `BASE` 改为实际 HTTPS 地址，TLS 透传到 `yearning-frontend:443`，跳过 NodePort。

```bash
BASE=https://192.168.2.100:30443
kubectl create namespace yearning
kubectl -n yearning create secret tls yearning-web-tls --cert=/secure/tls.crt --key=/secure/tls.key
kubectl -n yearning create configmap yearning-web --from-literal=public-url="$BASE"
cp -n deploy/.env.example .runtime/yearning/app.env
vi .runtime/yearning/app.env
```

按[模板](../deploy/.env.example)填写 `app.env`，每行 `KEY=value`，不加引号或 `export`。Web 从 ConfigMap 读取入口，不使用文件中的 `FRONT_*` 和 `WEB_*`。

- `MYSQL_ADDR`、`MYSQL_DB`、`MYSQL_USER`、`MYSQL_PASSWORD`：Pod 可达的 `主机:端口` 和已有 utf8mb4 平台库、账号、密码。账号须能维护表结构。
- `SECRET_KEY`、`RPC_TOKEN`：首次分别用 `openssl rand -hex 32` 生成。升级保留原主密钥。引擎从同一 Secret 读取 `RPC_TOKEN`；在线 DDL 另配[引擎 Secret](../deploy/k8s/engine.yaml) `yearning-engine-options`。
- 默认清单未启用本地管理员。按 [OIDC 指南](SSO_OIDC.md#由部署配置管理)配置 `OIDC_ENABLE=true`、`SSO_ENABLE=false`、Issuer、客户端 ID、密钥、`OIDC_REDIRECT_URI` 和首批管理员 `OIDC_ADMIN_SUBJECTS`。回调示例：`https://192.168.2.100:30443/sso/callback`。

首次导入或更新 API 配置（确认同名 Secret 归本应用管理）：

```bash
kubectl -n yearning create secret generic yearning-secrets \
  --from-env-file=.runtime/yearning/app.env --dry-run=client -o yaml |
  kubectl apply --server-side -f -
```

## 3. 初始化空库

**仅首次空库执行**，已初始化的库直接发布。确认 Job 成功及初始化日志；失败先排查，不重复提交。

```bash
kubectl create -f "$OUT/install.yaml"
kubectl -n yearning wait --for=condition=complete job/yearning-install --timeout=600s
kubectl -n yearning logs job/yearning-install
```

## 4. 发布服务

按顺序发布，前一步就绪后再继续。不要直接应用整个清单目录。主备模式先看第 5.1 节。

```bash
kubectl apply -f "$OUT/engine.yaml"
kubectl -n yearning rollout status deployment/yearning-engine --timeout=300s
kubectl apply -f "$OUT/yearning.yaml"
kubectl -n yearning rollout status deployment/yearning --timeout=300s
kubectl apply -f "$OUT/frontend.yaml"
kubectl -n yearning rollout status deployment/yearning-frontend --timeout=300s
```

## 5. 开放入口与验收

仅 NodePort 方式执行 `kubectl apply -f deploy/k8s/nodeport.yaml`，限制各节点 `30443` 仅供企业内网访问。

```bash
kubectl -n yearning get pods,svc -o wide
kubectl -n yearning exec deployment/yearning -- wget -qO- http://127.0.0.1:8000/readyz
kubectl -n yearning exec deployment/yearning -- wget -qO- http://127.0.0.1:8000/health
curl -fsS "$BASE/front/" >/dev/null
curl -fsS "$BASE/sso/state"
```

打开 `$BASE/front/`，检查主实例 `engine.ok`、登录回跳、查询页 WebSocket 和退出。若返回 502，先查 API 就绪端点和 `kubectl -n yearning logs -l app=yearning --prefix --tail=100`。

### 5.1 可选：单主多备自动接管

在 `$OUT/yearning.yaml` 将 Deployment 的 `spec.replicas` 改为 `2`，在已有容器 `env` 追加 `- {name: YEARNING_STANDBY, value: "true"}`。副本分布到不同节点，保留 `Recreate` 和原探针。备机存活但不就绪，**用以下检查代替 API 的 `rollout status`**，确认两个 Pod 运行且仅一个就绪端点：

```bash
kubectl -n yearning get pods -l app=yearning -o wide
kubectl -n yearning get endpointslice -l kubernetes.io/service-name=yearning -o yaml
```

多副本验收时，上述 `exec` 命令中的 `deployment/yearning` 要换成就绪主 Pod 的名称。副本须同版本、同配置，直连同一可写 MySQL 并保持锁会话。`yearning_primary_instance` 锁跨库竞争。网络分区先隔离旧主与旧写节点，未知结果不得重放。引擎扩容另需[共享预算](engine-refactor/concurrency-design.md)。[实机切换仍待验证](PENDING_VALIDATION.md)。

## 6. 配置更新、升级与回退

仅更新 API 环境变量时，重新导入 Secret 后执行 `kubectl -n yearning rollout restart deployment/yearning`。改 `public-url` 后重启 `yearning-frontend`。轮换 `RPC_TOKEN` 须在维护窗口同步更新引擎和 API。

升级前备份平台库、配置、密钥及旧清单，按第 1 节生成新版并保留原部署定制。暂停新变更，等工单和在线 DDL 完成后停 API：

```bash
kubectl -n yearning scale deployment/yearning --replicas=0
kubectl -n yearning wait --for=delete pod -l app=yearning --timeout=180s
```

确认原主已退出，再按第 4、5 节发布和验收。回退须先确认表结构及队列兼容，再恢复配套配置和上一版 `OUT`，按同样顺序替换。升级和回退都跳过初始化 Job。
