# Yearning Docker 部署（Linux 服务器）

[文档导航](README.md) / [Compose 配置](../docker/docker-compose.yml)。以下命令使用 Bash。

四容器：`frontend`（Nginx 静态 + 同源反代）、`yearning`（仅 API）、`engine`（HTTP 审核引擎）、`mysql`。
前端、主程序和引擎使用同一版本源码构建；平台库使用 Compose 指定的 MySQL 镜像。

> 二进制 / systemd 部署见 [`DEPLOY_LINUX.md`](./DEPLOY_LINUX.md)；速查版见 [`../docker/README.md`](../docker/README.md)。

---

## 0. 架构

```
浏览器 → http://<IP>:8000 ─▶ frontend 容器（Nginx :80）
                                ├─ /            → 首页
                                ├─ /front/*     → Vite 产物（vite base=/front/）
                                └─ 其余         → 反代 yearning:8000（API、登录、OIDC）
                                                     ├─ HTTP ▶ yearning-engine:13307 ▶ 业务数据源及可选控制库
                                                     └─ MySQL ▶ mysql:3306（元数据）
```

| 项 | 说明 |
|---|---|
| 前端 | `yearning-frontend`，容器内 `:80`，宿主机 `0.0.0.0:8000` |
| 后端 | `yearning`，容器内 `:8000`，不映射宿主机 |
| 引擎 | `yearning-engine`，`:13307`，不映射宿主机；可用 `RPC_TOKEN` 启用共享令牌认证 |
| 跨域 | 默认同源反代；如另设跨域前端，显式配置允许的 `CorsOrigins` |
| 镜像 | `docker/frontend.Dockerfile` / `docker/Dockerfile` / `engine/Dockerfile`，均源码构建 |

---

## 1. 服务器准备

准备 Docker Engine、Compose v2、可拉取基础镜像的构建环境及持久磁盘。以下命令从仓库根目录执行：

```bash
docker version
docker compose version
```

生产环境建议 `FRONT_BIND_ADDR=127.0.0.1`，经宿主机 HTTPS 入口访问。不要对外暴露平台库 `3306`、引擎 `13307` 或指标端口。

---

## 2. 环境变量

| 变量 | 必填 | 说明 |
|---|---|---|
| `SECRET_KEY` | 是 | JWT 签名 + 数据源口令加密。**≥32 字符随机串**，<16 或模板值进程直接退出 |
| `MYSQL_ROOT_PASSWORD` / `MYSQL_USER` / `MYSQL_PASSWORD` | 是 | 首次创建 MySQL 容器所需；主程序用专用账号连接 `mysql:3306` |
| `MYSQL_DB` | 可选 | 默认 `Yearning_go`，在 MySQL 容器内映射为 `MYSQL_DATABASE` |
| `RPC_ADDR` | Compose 固定 | `yearning-engine:13307`，要改外部地址须修改服务环境映射，不能只写 `.env` |
| `RPC_TOKEN` | 建议 | 同一值传给主程序 `RPC_TOKEN` 和引擎 `ENGINE_AUTH_TOKEN`；留空不认证 |
| `ENGINE_OSC_DSN` / `ENGINE_OSC_KEY` | 在线 DDL 必需 | 仅传给引擎，要求独立持久库与稳定密钥，见第 8 节 |
| `Y_LANG` / `TZ` | 建议 | `zh_CN` / `Asia/Shanghai` |
| `FRONT_BIND_ADDR` / `FRONT_PORT` | 建议 | 默认 `0.0.0.0` / `8000` |
| `IS_DOCKER` | 自动 | compose 已设，跳过 `install` 的交互式确认 |

```bash
openssl rand -base64 32     # 填 SECRET_KEY
```

> **密钥投产不要更换**：换了之后全员掉线，且已保存的数据源口令无法解密。

---

## 3. 构建镜像

默认按第 4 节用 Compose 构建即可。若使用独立镜像仓库，可手工构建以下三个镜像，再把 `.env` 中三个 `*_IMAGE` 设置为对应的不可变版本标签，跳过重复构建。

```bash
cd /path/to/Yearning      # 前端/后端上下文都是仓库根目录

docker build -f docker/frontend.Dockerfile -t yearning-frontend:1.0.0 .
docker build -f docker/Dockerfile          -t yearning:1.0.0 .
docker build -f engine/Dockerfile          -t yearning-engine:1.0.0 ./engine   # 上下文是 engine/
```

- 前端使用 Node.js 24 和项目声明的 pnpm 构建，Nginx 托管静态资源。
- 主程序只嵌入占位页，业务页面来自前端镜像。
- 引擎使用独立模块编译，包含 gh-ost，运行镜像为 distroless，无 shell。
- 构建加速：`--build-arg NPM_REGISTRY=https://registry.npmmirror.com`、`--build-arg GOPROXY_URL=https://goproxy.cn,direct`（默认已开启）。
- ARM64：三个镜像都加 `--platform linux/arm64`（用 `docker buildx build`）。
- 离线：`docker save yearning-frontend:1.0.0 yearning:1.0.0 yearning-engine:1.0.0 | gzip > app.tgz`，目标机 `gunzip -c app.tgz | docker load`。

---

## 4. 部署

```bash
cd /path/to/Yearning/docker     # context: .. 必须相对此目录
cp -n .env.example .env && chmod 600 .env && vi .env
docker compose build
docker compose run --rm yearning /opt/Yearning install    # 仅首次安装到空库执行
docker compose up -d
docker compose ps && docker compose logs -f yearning frontend
```

访问 `http://<服务器IP>:8000`，初始账号 `admin` / `Yearning_admin`（**登录后立即改**）。

在内部网络通过前端容器检查 `/livez` 和 `/readyz`，确认主程序存活且已就绪，再检查 `/health` 的 `status` 与 `engine.ok`，最后验证登录、静态资源和隔离业务库的查询与工单。当前 Compose 的主程序健康检查请求根路径，不能代替这些检查。

- 不要把 `install` 写进常驻 `command`，否则每次重启重复初始化。
- 部署目录若不在仓库内，`build.context` 要改成源码绝对路径（或删掉 `build:` 只用已构建镜像）。
- 不用 Compose 时：建 `yearning` 网络，依次起 mysql、engine（`-addr :13307`）、执行 `install`、起后端（不映射端口）、起前端（`-p 8000:80`）。

平台库使用 `mysql:8.0`，数据挂载在 `docker/data/mysql`。已有库保留原数据和密钥。数据库版本迁移须单独规划并演练备份恢复，不要删除数据目录或对已有表重复初始化。

---

## 5. 自定义配置（可选）

如需调整归档、日志、允许来源或 gh-ost 参数，在 `docker/` 下从镜像兜底配置创建独立副本；环境变量仍优先。

```bash
cp -n conf.toml conf.local.toml && chmod 600 conf.local.toml
```

将下列挂载合并到 `yearning` 服务后重建该容器，确认进程有读取权限。不要将本地配置提交到仓库：

```yaml
        volumes:
            - ./conf.local.toml:/opt/conf.toml:ro
```

常用项（完整字段见仓库 `conf.toml.template`）：

```toml
[General]
LogLevel = "info"
CorsOrigins = "https://sql.example.com"
GhOstArgs = ""          # MySQL 工单可选内嵌 gh-ost；只接受白名单参数
ArchiveDays = 0          # >0 时归档终态工单与查询日志
```

---

## 6. HTTPS（宿主机 Nginx，可选）

前端容器处理静态资源与 API，宿主机终止 TLS 并转发到 `127.0.0.1:8000`。在外层入口限制 `/livez`、`/readyz`、`/health` 和 `/metrics` 只供可信网络访问。

```nginx
upstream yearning_frontend { server 127.0.0.1:8000; keepalive 32; }

server {
    listen 80;
    server_name sql.example.com;
    return 301 https://$host$request_uri;
}

server {
    listen 443 ssl http2;
    server_name sql.example.com;
    ssl_certificate     /etc/nginx/ssl/sql.example.com.pem;
    ssl_certificate_key /etc/nginx/ssl/sql.example.com.key;
    client_max_body_size 50m;

    # 公网入口不代理内部探针和监控。监控系统通过内部地址直连。
    location ~ ^/(livez|readyz|health|metrics)$ { return 404; }

    # AI 助手的阶段与完成事件通过 SSE 发送，不能缓冲
    location ~ ^/api/v4/ai-assistant/sessions/[^/]+/messages$ {
        proxy_pass http://yearning_frontend;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header Connection "";
        proxy_buffering off;
        proxy_cache off;
        gzip off;
        proxy_read_timeout 3600s;
    }

    location / {
        proxy_pass http://yearning_frontend;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_read_timeout 300s;
    }
}
```

```bash
sudo nginx -t && sudo systemctl reload nginx
```

- 前端是 hash 路由，无需 `try_files`；启用企业 SSO 时配置 `[Oidc].Issuer`、客户端凭据和对外回调地址，见 [OIDC 接入指南](SSO_OIDC.md)；也可使用 `OIDC_*` 环境变量。

---

## 7. 运维

以下命令在仓库 `docker/` 目录执行。

| 操作 | 命令 |
|---|---|
| 重建镜像 | `docker compose build` |
| 只发兼容前端 | `docker compose build frontend && docker compose up -d --no-deps frontend` |
| 维护停机 | 停止流量并排空后依次执行 `docker compose stop frontend`、`docker compose stop -t 60 yearning`、`docker compose stop -t 60 engine` |
| 日志 | `docker compose logs -f yearning`（或 `frontend` / `engine`） |
| 重置 admin | `docker compose run --rm yearning /opt/Yearning reset_super` |
| 进容器 | `docker compose exec frontend sh` / `... exec yearning sh`（engine 无 shell） |

### 备份和升级

1. 暂停新请求、自动任务和定时派发，等待在途变更与 OSC 收尾。核对未知结果；按上表停止三个应用容器，保留 MySQL 运行。
2. 备份平台库、控制库及受保护的 `.env`、自定义配置和密钥。以下仅备份平台库；检查命令退出码，并在隔离库验证能恢复。

```bash
umask 077
docker compose exec -T mysql sh -c 'exec mysqldump -uroot -p"$MYSQL_ROOT_PASSWORD" --single-transaction --default-character-set=utf8mb4 "$MYSQL_DATABASE"' > "yearning-$(date +%Y%m%d-%H%M%S).sql"
```

3. 使用同一版本源码与新标签构建或拉取三个镜像。执行 `docker compose up -d engine`，确认引擎启动后执行 `docker compose up -d yearning`。持锁主程序自动升级平台库并恢复队列；检查 `primary ready`，再执行 `docker compose up -d --force-recreate frontend` 刷新代理，按第 4 节核验。
4. 不重复运行 `install`，不将破坏性 `migrate` 用于例行升级。回退前确认旧程序与当前表结构、任务日志兼容；不兼容时需按备份恢复方案协调处理，单换旧标签不能还原数据。先核对目标库已发生的写入，禁止通过恢复旧队列重放变更。

---

## 8. 引擎独立部署

| 项 | 说明 |
|---|---|
| 地址 | 默认 `RPC_ADDR=yearning-engine:13307`，外置时改为引擎服务的内部可达地址 |
| 协议 | HTTP+JSON；健康检查 `/healthz`，Prometheus 指标用 `-metrics-addr` 另开端口 |
| 认证 | 默认不认证（仅容器内网）；跨网络时后端 `RPC_TOKEN` + 引擎 `ENGINE_AUTH_TOKEN` 用同一随机串 |
| TLS | 引擎 `-tls-cert/-tls-key`（可加 `-tls-client-ca` 做 mTLS），后端配 `RpcTLSCA`/`RpcTLSCert`/`RpcTLSKey` |
| 网络 | 只在内网，勿映射宿主机 |
| 依赖 | 访问业务数据源及按需配置的 MySQL 控制库，不读取平台工单表 |
| 多引擎 | 所有副本使用一致的资源预算、别名分组和共享 `ENGINE_GOVERNANCE_DSN`；未设置时复用 `ENGINE_OSC_DSN`，二者均空时仅进程内治理 |

启用 MySQL gh-ost 时，在独立持久 MySQL 实例或独立数据库上创建控制库与账号，在 `.env` 中配置 `ENGINE_OSC_DSN`、`ENGINE_OSC_KEY`；Compose 将二者只传给引擎。默认还复用此库进行共享资源治理，账号需具备 SELECT、INSERT、UPDATE、DELETE、CREATE、INDEX 权限。密钥为 `openssl rand -hex 32` 生成的 64 位十六进制串，所有引擎副本共用并备份。未配置会拒绝 OSC start，配置不完整或密钥不匹配会拒绝引擎启动。主程序元数据库维持 MySQL。源端回执要求 MySQL 8.x / InnoDB，接管只恢复对账，不自动重跑；详见[持久任务说明](engine-refactor/engine-ownership-implementation.md)。

当前 Compose 固定 `container_name`，没有透传 `ENGINE_GOVERNANCE_DSN` 或 `YEARNING_STANDBY`。仅写 `.env` 或使用 `--scale` 不会完成高可用部署。需要多副本时须调整编排、服务发现、环境映射、停机宽限和就绪路由；参考[共享预算](engine-refactor/concurrency-design.md)和[单主多备](DEPLOY_K8S.md#51-可选单主多备自动接管)。

---

## 9. 故障排查

| 现象 | 处理 |
|---|---|
| 日志 `SecretKey 强度不足或仍是模板示例值` | `SECRET_KEY` 未注入 / 太短 / 用了示例值 |
| `dial tcp ...:3306: connection refused` | MySQL 未就绪或地址错；确认 `MYSQL_ADDR=mysql:3306`、同 network |
| `Access denied for user` | 口令与 MySQL 首次初始化时创建的账号不一致（改口令需进库 `ALTER USER`） |
| 中文乱码 / 建表失败 | 元库不是 utf8mb4 |
| 首页只有一句"API 服务运行中" | 访问到了后端占位页：应访问前端容器 `8000` |
| 页面能开但 js/css 全 404 | 静态资源走 `/front/`，检查镜像内 `dist` 与 Nginx alias |
| 前端 502 | 后端未起，或后端换 IP 后 upstream 失效：`docker compose restart frontend` |
| 工单检测/执行报引擎连接错误 | 引擎未起、`RPC_ADDR` 与容器名不符、或不同 network |
| 上传 413 | Nginx `client_max_body_size` 太小（前端容器 + 宿主机两层都要设） |
| AI 助手无输出 | 未对 `/api/v4/ai-assistant/sessions/{session_id}/messages` 关缓冲，或容器无法出网访问模型 API |
| 时间差 8 小时 | 容器 `TZ`、MySQL `--default-time-zone` 未设 |
| 磁盘被日志占满 | 未配 `log-opts max-size` |
| `install` 报已存在表 | 重复初始化，不要再执行 |

---

## 附录

| 后端容器内命令 | 作用 |
|---|---|
| `/opt/Yearning install` / `run` / `reset_super` | 首次初始化 / 启动 / 重置 admin |

| 默认值 | |
|---|---|
| 前端入口 | `http://<IP>:8000` |
| 引擎地址 | `yearning-engine:13307` |
| 元数据库 | `Yearning_go`（utf8mb4） |
| 初始账号 | `admin` / `Yearning_admin` |
