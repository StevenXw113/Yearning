# Yearning Kubernetes 部署

状态：部署参考。适用范围：本仓库构建的前端、主应用和引擎镜像。更新日期：2026-12-19。

[文档导航](README.md) / [Docker 镜像说明](DEPLOY_DOCKER.md) / [用户指南](USER_GUIDE.md)。以下命令使用 Linux / macOS 的 POSIX shell；示例尚未在真实 Kubernetes 集群验收，统一跟踪见[待验证清单](PENDING_VALIDATION.md)。

## 1. 部署结构与前置条件

```text
浏览器 → HTTPS 入口 → yearning-frontend:80（Nginx）
                        ├─ 静态页面及 /front/ 资源
                        └─ yearning:8000（主应用）
                              ├─ MySQL 元数据库（外部持久化实例）
                              └─ yearning-engine:13307（独立引擎）
                                    ├─ 业务数据源（元数据、审核、查询与执行）
                                    └─ MySQL 控制库（共享预算、在线 DDL，按需配置）
```

本示例在 `yearning` namespace 中创建三个 Deployment 和三个 ClusterIP Service，元数据库使用已有 MySQL。默认主应用 `replicas: 1`、`strategy.type: Recreate`。需要备用副本时按第 5.1 节同时修改副本数和环境变量。两种模式均须保留 MySQL 命名锁，禁止关闭互斥；不启用 HPA。备用副本不分摊业务流量，升级仍可能中断服务。

Recreate 控制 Deployment 更新时的新旧 Pod 顺序，不能替代应用锁或故障节点隔离。迁移现有实例时，先停旧主应用，确认没有执行中的工单和 OSC，再启动集群内主应用。

部署前确认：

- 当前 `kubectl` context 指向目标集群，有 namespace、Secret、ConfigMap、Job、Deployment、Service 的操作权限；需要域名访问时还需已有的 Ingress controller 和 TLS 证书。
- 集群节点可拉取私有镜像，构建架构与节点 CPU 架构一致。三种镜像来自同一份代码，使用固定 tag 或 digest。
- 已创建 utf8mb4 元数据库与专用账号，并可从 Pod 网络访问。首次初始化需要建表权限；升级前备份元数据库和原 `SECRET_KEY`。
- 主应用访问平台 MySQL 和引擎，只有引擎访问业务数据源及可选控制库。不要把宿主机的 `127.0.0.1` 当作 Pod 内可达地址。
- NetworkPolicy 按上述方向及实际 DNS 放行。邮件、OIDC、AI 等出口按启用功能配置。

本示例不在 Pod 临时文件系统中运行 MySQL。若使用集群内 MySQL，应单独落实持久卷、数据库备份和恢复，并将 Service 地址填入 `MYSQL_ADDR`。

## 2. 构建与推送镜像

在仓库根目录执行，替换镜像仓库为实际地址：

```sh
REGISTRY=registry.example.com/team
TAG=$(git rev-parse --short=12 HEAD)

docker build -f docker/frontend.Dockerfile -t "$REGISTRY/yearning-frontend:$TAG" .
docker build -f docker/Dockerfile -t "$REGISTRY/yearning:$TAG" .
docker build -f engine/Dockerfile -t "$REGISTRY/yearning-engine:$TAG" ./engine

docker push "$REGISTRY/yearning-frontend:$TAG"
docker push "$REGISTRY/yearning:$TAG"
docker push "$REGISTRY/yearning-engine:$TAG"
```

下文 YAML 中的 `registry.example.com/team` 和 `RELEASE_TAG` 必须替换为上述实际值，包括初始化 Job。构建时应使用已提交的目标代码，避免同一 tag 对应不同源码。镜像构建上下文和入口分别见 [前端 Dockerfile](../docker/frontend.Dockerfile)、[主应用 Dockerfile](../docker/Dockerfile)、[引擎 Dockerfile](../engine/Dockerfile)。

私有仓库的拉取凭据按集群规范配置为同 namespace 的 `imagePullSecrets` 或 ServiceAccount；有需要时在下方所有 Pod template（包括 Job）的 `spec` 中加入已有的拉取 Secret。`automountServiceAccountToken: false` 仅关闭 Pod 内 API token 挂载，不用于配置镜像凭据。

## 3. Namespace、配置和密钥

```sh
kubectl config current-context
kubectl create namespace yearning
```

将以下内容保存为 `config.yaml`，修改元数据库主机、端口及库名：

```yaml
apiVersion: v1
kind: ConfigMap
metadata:
  name: yearning-env
  namespace: yearning
data:
  MYSQL_ADDR: "mysql.example.internal:3306"
  MYSQL_DB: "Yearning_go"
  RPC_ADDR: "yearning-engine:13307"
  IS_DOCKER: "is_docker"
  Y_LANG: "zh_CN"
  TZ: "Asia/Shanghai"
```

在本机受限目录准备 `/secure/yearning/credentials.env`，文件权限设为 600；以下仅为键名示例，替换占位值后再创建 Secret：

```dotenv
SECRET_KEY=REPLACE_WITH_RANDOM_KEY_AT_LEAST_32_CHARACTERS
RPC_TOKEN=REPLACE_WITH_ANOTHER_RANDOM_TOKEN
MYSQL_USER=yearning
MYSQL_PASSWORD=REPLACE_WITH_DATABASE_PASSWORD
ENGINE_OSC_DSN=yearning_osc:REPLACE_WITH_CONTROL_DB_PASSWORD@tcp(mysql-control:3306)/yearning_osc
ENGINE_OSC_KEY=REPLACE_WITH_64_HEX_CHARACTERS
```

首次安装分别用 `openssl rand -hex 32` 为 `SECRET_KEY`、`RPC_TOKEN` 和启用 OSC 时的 `ENGINE_OSC_KEY` 生成独立随机值。未启用 OSC 时省略其 DSN 与密钥。迁移已有部署保留原密钥和控制库，限制凭据文件和 Secret 的读取权限。

```sh
kubectl apply -f config.yaml
kubectl -n yearning create secret generic yearning-secrets \
  --from-env-file=/secure/yearning/credentials.env
```

`RPC_TOKEN` 同时提供给主应用和引擎：主应用变量名为 `RPC_TOKEN`，引擎变量名为 `ENGINE_AUTH_TOKEN`。该令牌校验调用方，不对 HTTP 流量加密；需要链路 TLS / mTLS 时，按[引擎说明](../engine/README.md)及[开发指南](DEVELOPMENT.md)配置两端证书。

启用 gh-ost 前单独创建持久 MySQL 控制库及账号；所有引擎副本配置相同 `ENGINE_OSC_DSN` / `ENGINE_OSC_KEY`，后者用 `openssl rand -hex 32` 生成并独立备份。此配置保存引擎任务、所有权、取消意图和加密连接信息。没有配置时拒绝启动 OSC；日志库与目标库故障时保留 unknown，Pod 重建只恢复对账，不自动续跑复制。控制库不得放在 Pod 临时文件系统。配置与清理规则见[实施指南](engine-refactor/engine-ownership-implementation.md)。

引擎多副本必须共享治理控制库和同一套预算、别名分组。默认复用 `ENGINE_OSC_DSN`，此时控制账号也要具备治理表所需的 DELETE 权限（见[引擎配置](../engine/README.md#并发与连接预算)）；要独立配置时，在 Secret 和引擎 Deployment 的 `env` 中增加 `ENGINE_GOVERNANCE_DSN` 映射。两个 DSN 都为空时只有进程内限额，详见[并发治理](engine-refactor/concurrency-design.md)。

`MYSQL_*`、主密钥和引擎地址通过环境变量覆盖镜像内 `/opt/conf.toml`。OIDC 可通过 `OIDC_*` 环境变量配置（见 [SSO 接入](SSO_OIDC.md)）；主程序的 gh-ost 参数、归档等可通过 ConfigMap 挂载 `/opt/conf.toml`，沿用 [docker/conf.toml](../docker/conf.toml) 的结构，凭据仍由 Secret 注入。保持实例锁启用。

## 4. 首次初始化元数据库

只在新建的空元数据库上执行；迁移或常规升级跳过本节。保存为 `install-job.yaml`，替换镜像地址与 tag：

```yaml
apiVersion: batch/v1
kind: Job
metadata:
  name: yearning-install
  namespace: yearning
spec:
  backoffLimit: 0
  activeDeadlineSeconds: 600
  template:
    metadata:
      labels:
        app: yearning-install
    spec:
      restartPolicy: Never
      automountServiceAccountToken: false
      containers:
        - name: install
          image: registry.example.com/team/yearning:RELEASE_TAG
          args: ["/opt/Yearning", "install", "-c", "/opt/conf.toml"]
          envFrom:
            - configMapRef:
                name: yearning-env
            - secretRef:
                name: yearning-secrets
          resources:
            requests: {cpu: "100m", memory: "128Mi"}
            limits: {cpu: "1", memory: "1Gi"}
```

```sh
kubectl apply --dry-run=server -f install-job.yaml
kubectl apply -f install-job.yaml
kubectl -n yearning wait --for=condition=complete job/yearning-install --timeout=600s
kubectl -n yearning logs job/yearning-install
```

确认 Job 成功且元数据库中表和初始账号已创建，再启动主应用。初始化失败时先查日志和实际表状态，不把 Job 自动重试当作数据库回滚；本示例保留 Job 便于查证。不要把 `install` 放入主应用的常驻命令或每次启动都会执行的 initContainer。

## 5. 服务与工作负载

保存为 `workloads.yaml`。三个 Service 名称与应用配置、前端 Nginx 的 `yearning:8000` 上游匹配，不要只修改其中一处。

```yaml
apiVersion: v1
kind: Service
metadata:
  name: yearning
  namespace: yearning
spec:
  selector: {app: yearning}
  ports:
    - name: http
      port: 8000
      targetPort: http
---
apiVersion: v1
kind: Service
metadata:
  name: yearning-engine
  namespace: yearning
spec:
  selector: {app: yearning-engine}
  ports:
    - name: http
      port: 13307
      targetPort: http
---
apiVersion: v1
kind: Service
metadata:
  name: yearning-frontend
  namespace: yearning
spec:
  selector: {app: yearning-frontend}
  ports:
    - name: http
      port: 80
      targetPort: http
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: yearning-engine
  namespace: yearning
spec:
  replicas: 1
  selector:
    matchLabels: {app: yearning-engine}
  template:
    metadata:
      labels: {app: yearning-engine}
    spec:
      automountServiceAccountToken: false
      terminationGracePeriodSeconds: 60
      containers:
        - name: engine
          image: registry.example.com/team/yearning-engine:RELEASE_TAG
          args: ["-addr", ":13307"]
          ports:
            - name: http
              containerPort: 13307
          env:
            - name: ENGINE_AUTH_TOKEN
              valueFrom:
                secretKeyRef:
                  name: yearning-secrets
                  key: RPC_TOKEN
            - name: ENGINE_OSC_DSN
              valueFrom:
                secretKeyRef:
                  name: yearning-secrets
                  key: ENGINE_OSC_DSN
                  optional: true
            - name: ENGINE_OSC_KEY
              valueFrom:
                secretKeyRef:
                  name: yearning-secrets
                  key: ENGINE_OSC_KEY
                  optional: true
          startupProbe:
            httpGet: {path: /healthz, port: http}
            periodSeconds: 5
            failureThreshold: 60
          readinessProbe:
            httpGet: {path: /healthz, port: http}
            periodSeconds: 5
          livenessProbe:
            httpGet: {path: /healthz, port: http}
            periodSeconds: 10
            failureThreshold: 3
          resources:
            requests: {cpu: "250m", memory: "256Mi"}
            limits: {cpu: "2", memory: "2Gi"}
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: yearning
  namespace: yearning
spec:
  replicas: 1
  strategy:
    type: Recreate
  selector:
    matchLabels: {app: yearning}
  template:
    metadata:
      labels: {app: yearning}
    spec:
      automountServiceAccountToken: false
      terminationGracePeriodSeconds: 60
      containers:
        - name: yearning
          image: registry.example.com/team/yearning:RELEASE_TAG
          args: ["/opt/Yearning", "run", "-c", "/opt/conf.toml", "-p", "8000"]
          ports:
            - name: http
              containerPort: 8000
          envFrom:
            - configMapRef:
                name: yearning-env
            - secretRef:
                name: yearning-secrets
          startupProbe:
            httpGet: {path: /livez, port: http}
            periodSeconds: 5
            failureThreshold: 60
          readinessProbe:
            httpGet: {path: /readyz, port: http}
            periodSeconds: 5
          livenessProbe:
            httpGet: {path: /livez, port: http}
            periodSeconds: 10
            failureThreshold: 3
          resources:
            requests: {cpu: "100m", memory: "128Mi"}
            limits: {cpu: "1", memory: "1Gi"}
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: yearning-frontend
  namespace: yearning
spec:
  replicas: 1
  selector:
    matchLabels: {app: yearning-frontend}
  template:
    metadata:
      labels: {app: yearning-frontend}
    spec:
      automountServiceAccountToken: false
      containers:
        - name: frontend
          image: registry.example.com/team/yearning-frontend:RELEASE_TAG
          ports:
            - name: http
              containerPort: 80
          startupProbe:
            httpGet: {path: /, port: http}
            periodSeconds: 5
            failureThreshold: 60
          readinessProbe:
            httpGet: {path: /, port: http}
            periodSeconds: 5
          livenessProbe:
            httpGet: {path: /, port: http}
            periodSeconds: 10
            failureThreshold: 3
          resources:
            requests: {cpu: "50m", memory: "64Mi"}
            limits: {cpu: "500m", memory: "256Mi"}
```

资源值是起始示例，按查询结果规模、并发和业务工单调整。`terminationGracePeriodSeconds` 只是退出宽限期，不保证长时间执行的工单或 OSC 会自动续跑；更新前应停止新变更并等待在途任务结束。

主应用 `/livez` 表示进程可响应，`/readyz` 仅当前已完成初始化的主实例返回 200。`/health` 在主实例引擎降级时仍可返回 HTTP 200，不能把 Ready 当作数据库或引擎可用的证明。引擎 `/healthz` 同样只表示引擎进程可响应。实际依赖状态和权限需按第 7 节核对。

```sh
kubectl apply --dry-run=server -f workloads.yaml
kubectl apply -f workloads.yaml
kubectl -n yearning rollout status deployment/yearning-engine --timeout=300s
kubectl -n yearning rollout status deployment/yearning --timeout=300s
kubectl -n yearning rollout status deployment/yearning-frontend --timeout=300s
kubectl -n yearning get pods,svc
```

### 5.1 可选：单主多备自动接管

首次启用前停止旧版本，备份并确认所有主应用运行同一版本、相同主密钥、资源预算、元数据库和引擎配置。所有副本必须访问**同一台可写 MySQL 服务端**，连接必须保持会话，不允许读写分流或会话复用。锁名固定为 `yearning_primary_instance`，同一服务端的不同库也会竞争。命名锁不提供跨数据库写节点的强制隔离；切换数据库或出现网络分区、旧节点长时间暂停时，先在基础设施侧隔离旧写节点和旧主进程。不要以此替代数据库高可用或引擎共享治理。

将以下字段合并到 `workloads.yaml` 的 **yearning Deployment**（不是完整清单）。保留前述 `Recreate`、60 秒退出宽限期、探针及 `envFrom`，将副本分散到不同节点。默认不开启；仅增加副本数而不设置开关会导致竞争失败的进程退出。

```yaml
spec:
  replicas: 2
  template:
    spec:
      containers:
        - name: yearning
          env:
            - name: YEARNING_STANDBY
              value: "true"
```

- 备机每 2 秒重试被占用的锁；元数据库连接或 SQL 异常按启动失败处理。备机 `/livez` 为 200，`/readyz` 和业务请求为 503。不要启用 `publishNotReadyAddresses`。主实例每 2 秒在原会话上核对锁归属，单次限时 2 秒，失败立即撤销就绪并退出，不在原进程重抢。
- 启用开关后每次获锁先等 6 秒，再验证锁、升级、加载配置、恢复工单并复核锁。切换时间还取决于旧会话释放、迁移和端点刷新，不能按 6 秒承诺恢复时间。连接和在途登录可能中断，客户端应重新连接；禁止盲重发变更。
- 正常停机先撤销就绪、取消调度，最多等待 30 秒收尾，在途 HTTP、WebSocket 和执行任务退出后显式释放锁。超时则非零退出，由进程退出关闭持锁会话。切换后只有确认没有派发的 `claimed` 等待工单可重新排队，`unknown` 需人工核对；远程 OSC 仅查询状态，不再次启动。
- **验收与告警按单主判断**：稳定时两个 Pod 都 Running，只有一个 Ready。备用 Pod 长期不 Ready，Deployment 可能报告进度超时，因此本模式下第 5、8 节的 `rollout status deployment/yearning` 不作为成功条件。核对所有副本镜像、重启次数和唯一就绪端点，按第 7 节验证功能；如发布系统强制所有副本 Ready，保持默认单副本模式。

```sh
kubectl -n yearning get pods -l app=yearning -o wide
kubectl -n yearning get endpointslice -l kubernetes.io/service-name=yearning -o yaml
```

回到单副本时按第 8 节维护窗口先停全部副本，再以 `replicas: 1` 且不设置 `YEARNING_STANDBY` 的清单启动。真实故障演练和关闭条件见[统一清单](PENDING_VALIDATION.md)。

## 6. 对外访问

临时验证可只转发前端端口：

```sh
kubectl -n yearning port-forward --address 127.0.0.1 service/yearning-frontend 8080:80
```

访问 `http://127.0.0.1:8080`。对外使用已有 HTTPS 入口；以下为可选的 `ingress.yaml`，替换 IngressClass、域名与已存在的 TLS Secret：

```yaml
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: yearning
  namespace: yearning
spec:
  ingressClassName: your-ingress-class
  tls:
    - hosts: [yearning.example.com]
      secretName: yearning-tls
  rules:
    - host: yearning.example.com
      http:
        paths:
          - path: /
            pathType: Prefix
            backend:
              service:
                name: yearning-frontend
                port:
                  number: 80
```

```sh
kubectl apply --dry-run=server -f ingress.yaml
kubectl apply -f ingress.yaml
```

入口将 `/` 原样转发到前端，不改写 `/front/`、API 或 WebSocket 路径。WebSocket Upgrade、AI SSE 不缓冲、长连接超时和请求体大小需按所用 controller 配置；这些设置不是通用 Ingress 字段，示例不写入特定 controller 的注解。

只发布前端入口，主应用 8000 和引擎 13307 保持 ClusterIP。前端会代理 `/livez`、`/readyz`、`/health` 和 `/metrics`；在外部入口限制这些路径，仅向运维和监控网络开放。

## 7. 上线核验

在保持端口转发的终端之外，另开终端执行：

```sh
curl -fsS http://127.0.0.1:8080/readyz
curl -fsS http://127.0.0.1:8080/health
kubectl -n yearning logs -l app=yearning --prefix --tail=100
kubectl -n yearning logs deployment/yearning-engine --tail=100
```

核对 `/health` 的 `status: ok`、`engine.ok: true`。`engine.ok` 是应用记录的引擎调用健康状态，不能代替真实源功能验证。首次账号为 `admin` / `Yearning_admin`，登录后立即更改。

随后在隔离业务库完成：数据源连接 → 查询与元数据 → 普通工单审核及执行 → 高危工单未特批拦截 → DBA 特批后执行 → 普通 error 仍阻断。审批范围见 [DBA 特批策略](engine-refactor/dba-approval.md)。浏览器再验证静态资源、WebSocket 查询、工单详情；启用 AI 时验证 SSE 增量返回。

## 8. 升级、配置更新与回退

发布前备份元数据库、主密钥和已审核的部署配置，保存三种镜像的旧 tag / digest。先停止新的变更操作，等当前执行和 OSC 结束，再更新；不要在不同组件切换版本的中间阶段接收变更。

在本地部署目录中维护新的 `workloads.yaml`，三种镜像同步更新。主应用先缩容为 0，更新引擎并等待就绪后，再应用完整配置以更新主应用和前端。下方 `set image` 的镜像必须与新 `workloads.yaml` 中的引擎镜像完全一致：

```sh
kubectl -n yearning scale deployment/yearning --replicas=0
kubectl -n yearning wait --for=delete pod -l app=yearning --timeout=180s
kubectl -n yearning set image deployment/yearning-engine engine=registry.example.com/team/yearning-engine:RELEASE_TAG
kubectl -n yearning rollout status deployment/yearning-engine --timeout=300s
kubectl apply -f workloads.yaml
kubectl -n yearning rollout status deployment/yearning --timeout=300s
kubectl -n yearning rollout status deployment/yearning-frontend --timeout=300s
```

重新执行第 7 节。前端 Nginx 指向稳定的 `yearning` Service；保留其 ClusterIP，不通过删建 Service 升级，否则应重启前端让上游 DNS 重新解析。不要因为 Pod 暂时不 Ready 就强制删除有在途工单的进程。

ConfigMap 或 Secret 中作为环境变量注入的值更新后，需要替换相应 Pod。常规配置更新可重新创建主应用；引擎共享令牌变更应在维护窗口同时更新主应用和引擎。主密钥不能作为常规配置轮换。

回退时使用已保存、三种镜像版本配套的旧 `workloads.yaml`，按同样停主应用和发布顺序执行。镜像回退不会撤销数据库结构或业务数据变化；如发生不兼容数据库迁移，应先确定数据库恢复步骤。升级和回退均不重复执行初始化 Job，也不随意运行 `migrate`。

## 9. 排障

| 现象 | 核对方向 |
| --- | --- |
| `ImagePullBackOff` | 镜像仓库、tag、节点架构与同 namespace 的拉取凭据 |
| 主应用启动失败，提示实例锁 | 核对旧实例是否仍在运行；默认只启动一份，热备模式检查第 5.1 节开关与探针 |
| 初始化 Job 失败 | 元数据库网络、账号建表权限、字符集和日志；确认实际表状态再处理 |
| Pod Ready 但审核不可用 | 检查 `/health` 的 `engine.ok`、令牌是否同值、Service 端点和真实数据源连接 |
| 引擎容器无法执行 `sh` / `curl` | 当前镜像为 distroless，使用容器日志、HTTP 探针及集群已有调试方式 |
| 前端 502 | `yearning` Service、8000 端口、主应用 readiness；Service 重建后重启前端 |
| 首页正常，查询 WebSocket 失败或 SSE 无增量 | 入口 Upgrade 转发、路径改写、缓冲及长连接超时 |
| 只能看到 API 占位页 | 访问了后端；外部入口应指向 `yearning-frontend:80` |
| Pod 重建后找不到数据 | 元数据库误放在临时容器，或 `MYSQL_ADDR` / `MYSQL_DB` 指向不同库 |

`kubectl describe pod` 和 `kubectl logs --previous` 可用于查看事件和重启前日志。排障输出按环境要求脱敏，不导出整个 Secret 或含口令的配置到工单。

## 10. 官方参考与验证边界

- [Deployment 与 Recreate 策略](https://kubernetes.io/docs/concepts/workloads/controllers/deployment/)
- [Job](https://kubernetes.io/docs/concepts/workloads/controllers/job/)
- [ConfigMap](https://kubernetes.io/docs/concepts/configuration/configmap/) / [Secret](https://kubernetes.io/docs/concepts/configuration/secret/)
- [启动、就绪和存活探针](https://kubernetes.io/docs/tasks/configure-pod-container/configure-liveness-readiness-startup-probes/)
- [Ingress](https://kubernetes.io/docs/concepts/services-networking/ingress/)

部署示例不能代替真实集群验收。使用前先在目标集群执行 server dry-run，再完成隔离业务库测试。单主多备演练与关闭条件见[待验证清单 PV-009](PENDING_VALIDATION.md)。
