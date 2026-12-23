# 使用 Docker Compose 部署 Yearning

[部署导航](README.md) · [Kubernetes 部署](DEPLOY_K8S.md) · [Compose 清单](../deploy/compose.yaml) · [环境变量模板](../deploy/.env.example)

适用于一台已安装 Docker Engine 和 Compose v2 的 Linux 主机。以下 Bash 命令从仓库根目录开始。使用 `deploy/` 下的清单，部署前端、主程序和审核引擎三个服务。平台 MySQL 由现有环境提供。

```text
浏览器 → 服务器 IP:8000 → frontend:80 → yearning:8000 → engine:13307
```

只有前端发布宿主机端口。Nginx 提供页面和 `/front/` 静态资源，将登录、API、WebSocket 和 SSE 转发给主程序。默认使用单主程序、单引擎。

## 1. 填写应用配置

首次部署时创建本地配置文件。已有环境保留原配置和 `SECRET_KEY`，尤其是从其他部署方式迁入时。

```bash
cd deploy
umask 077
cp -n .env.example .env
chmod 600 .env
vi .env
```

下文命令均在 `deploy/` 执行。运行 `docker compose` 时不要混用 `docker/` 目录里的另一份清单。

| 变量 | 填写方式 |
| --- | --- |
| `MYSQL_ADDR`、`MYSQL_DB`、`MYSQL_USER`、`MYSQL_PASSWORD` | 现有平台库的 `主机:端口`、库名、用户名和密码。地址须能从主程序容器访问。 |
| `SECRET_KEY` | 首次部署用 `openssl rand -hex 32` 生成并保存。后续沿用原值，否则已保存的数据源密码无法解密。 |
| `RPC_TOKEN` | 再独立生成一个随机值。清单将它同时传给主程序和引擎。 |
| `FRONT_BIND_ADDR`、`FRONT_PORT` | 可追加到 `.env`，默认 `0.0.0.0`、`8000`。仅供本机反向代理访问时绑定 `127.0.0.1`。 |
| `Y_LANG`、`TZ` | 默认 `zh_CN`、`Asia/Shanghai`。 |

如口令含 `$` 或 `#`，在 Compose 的 `.env` 中用单引号包住原值。主程序的 `RPC_ADDR` 由清单固定为 `engine:13307`。需要在线 DDL 时，按[引擎说明](../engine/README.md)通过部署环境向 Compose 提供 `ENGINE_OSC_DSN` 和 `ENGINE_OSC_KEY`，两项配套使用。

## 2. 准备镜像

使用同一版本的源码构建三个镜像。`config --quiet` 检查清单和必填变量，不打印展开后的凭据。

```bash
docker compose config --quiet
docker compose build
```

已有同版本私有镜像时，改为在 `.env` 中填写 `FRONTEND_IMAGE`、`YEARNING_IMAGE`、`ENGINE_IMAGE` 的完整地址和固定标签，执行 `docker compose pull`，跳过构建。发布前记录这组三个镜像的版本。

## 3. 初始化并启动

**仅首次安装到空平台库**时执行下面的命令，创建 Yearning 应用表和初始账号。已经安装过或正在升级时直接跳到启动步骤。

```bash
docker compose run --rm --no-deps yearning /opt/Yearning install
```

确认初始化成功后启动。前端会等主程序 `/readyz` 返回成功后再启动。

```bash
docker compose up -d --no-build
docker compose ps
docker compose logs --tail=100 yearning engine frontend
```

浏览器访问 `http://<服务器内网IP>:8000/`。首次登录使用 `admin` / `Yearning_admin`，登录后立即修改密码。如仅看到 API 占位页，检查访问地址是否指向 `frontend`。

## 4. 可选：内网 IP 接入企业 SSO

假设用户访问 `http://192.168.2.100:8000/`，在 `deploy/.env` 中**修改已有项**：

```dotenv
SSO_ENABLE=true
SSO_ALLOW_HTTP=true
SSO_REDIRECT_URI=http://192.168.2.100:8000/sso/callback
```

同时按[企业平台 SSO 指南](SSO_HTTP.md)填写门户、服务端地址、应用编码、客户端 ID、密钥标识与密钥。向平台登记上面的回调和 `http://192.168.2.100:8000/sso/backchannel-logout`。把示例 IP 和端口替换为实际入口。HTTP 仅用于平台允许的受控内网联调；使用 HTTPS 时关闭 `SSO_ALLOW_HTTP`。标准 OIDC 另见 [OIDC 指南](SSO_OIDC.md)。

在运行中的环境修改这些变量后，重新创建主程序，等 `docker compose ps` 显示 `yearning` 为 `healthy` 后再重启前端，让 Nginx 重新解析主程序地址：

```bash
docker compose up -d --no-build --no-deps --force-recreate --wait yearning
docker compose restart frontend
```

## 5. 确认服务状态

在部署主机执行，按实际绑定地址和端口调整 `BASE`：

```bash
BASE=http://127.0.0.1:8000
curl -fsS "$BASE/readyz"
curl -fsS "$BASE/health"
curl -fsS "$BASE/sso/state"
```

`/readyz` 返回 200 表示主程序已就绪。`/health` 还要看 `engine.ok`；它反映最近的引擎调用。`/sso/state` 中 `payload.enabled` 应与配置一致。登录后打开查询页，确认 WebSocket 建连，并用已授权的数据源执行一次只读查询。更多指标见[可观测性](OBSERVABILITY.md)。

| 现象 | 优先检查 |
| --- | --- |
| 主程序未就绪 | 查看 `docker compose logs --tail=100 yearning`，检查必填变量、外部连接及旧主实例是否仍在运行。 |
| 首页 502 | 检查 `yearning` 状态。单独替换过主程序时执行 `docker compose restart frontend`。 |
| 页面正常但审核不可用 | 查 `engine` 日志，确认两端令牌一致、引擎能访问目标数据源。 |
| SSO 回调后回到登录页 | 核对实际浏览器地址、回调白名单、协议与端口；确认代理传递 Cookie。 |

## 6. 升级和回退

1. 先准备新版本的三个镜像，保留上一版镜像标签、配置和密钥，确认已有可恢复备份。使用本地构建时先给旧镜像保留独立标签，避免被 `:local` 覆盖。
2. 暂停新变更，等待执行中工单和在线 DDL 完成。维护窗口内执行下列命令：

```bash
docker compose stop frontend yearning
docker compose up -d --no-build --force-recreate engine yearning frontend
docker compose ps
```

3. 重做第 5 节核对。主程序启动时自动处理应用表升级。回退前确认旧版兼容当前表结构和队列，再恢复旧镜像组合与配置，执行相同替换步骤。升级与回退均跳过 `install`。
