# Docker Compose 单机部署

Linux + Docker Compose v2，使用已有的 MySQL 平台库。只向内网开放 Echo Web 的 HTTPS 端口，无需域名或 Nginx。

```text
浏览器 → 内网 IP:FRONT_PORT → frontend:8443 → yearning:8000 → engine:13307
```

## 1. 准备配置和证书

从仓库根目录进入 `deploy/`，下文命令均在该目录执行。已有环境沿用原配置。

```bash
cd deploy
umask 077
cp -n .env.example .env
chmod 600 .env
vi .env
```

按[环境变量模板](../deploy/.env.example)填写：

| 配置 | 要求 |
| --- | --- |
| `FRONT_BIND_ADDR`、`FRONT_PORT` | 实际内网 IPv4 和对外端口（默认 `443`）。容器内仍为 `8443`。 |
| `WEB_PUBLIC_URL` | 直接访问时留空，自动使用上面的 IP 和端口。已填写的值优先，不能带路径或末尾斜杠。 |
| `WEB_SELF_SIGNED_YEARS` | `0` 使用外部证书（默认）；`1`～`10` 为新自签证书的有效年数。 |
| `MYSQL_ADDR`、`MYSQL_DB`、`MYSQL_USER`、`MYSQL_PASSWORD` | 容器可达的 `主机:端口`、平台库名、账号、密码。库用 utf8mb4，账号可建表和升级表结构。含 `$` 或 `#` 的值用单引号包裹。 |
| `SECRET_KEY`、`RPC_TOKEN` | 首次分别用 `openssl rand -hex 32` 生成。迁移和升级保留原 `SECRET_KEY`，否则无法解密已有数据源密码。引擎令牌由[清单](../deploy/compose.yaml)同步。 |

例如，直接访问 `https://192.168.2.100:9443` 并生成 10 年自签证书：

```dotenv
FRONT_BIND_ADDR=192.168.2.100
FRONT_PORT=9443
WEB_PUBLIC_URL=
WEB_SELF_SIGNED_YEARS=10
```

- **自签证书**：构建或拉取镜像后执行第 3 节的首次签发命令。仅向客户端分发并信任 `tls.crt`，不要分发私钥。终端或企业 SSO 不接受自签证书时，使用受信任的企业 CA。
- **外部证书**：将含入口 IP SAN 的证书链和私钥放在 `certs/tls.crt`、`certs/tls.key`，确保容器组 `65532` 可读取（目录 `0750`、文件 `0640`）。不要提交 `.env` 或私钥。

## 2. 选择登录方式

**没有默认密码。** 以下两种方式均保持 `SSO_ENABLE=false`。使用旧协议的环境改按 [SDK / HTTP SSO](SSO_HTTP.md) 配置，不与 OIDC 同时启用。

- **部署管理 OIDC**：按 [OIDC 指南](SSO_OIDC.md#由部署配置管理)填写 `OIDC_ENABLE=true`、Issuer、客户端 ID、密钥、回调地址和首批管理员的 `OIDC_ADMIN_SUBJECTS`。此时平台内的 OIDC 配置只读。
- **在平台管理 OIDC**：将 [docker/conf.toml](../docker/conf.toml) 复制到宿主机 `/etc/yearning/conf.toml`，追加下方配置。在 `.env` 留空 `OIDC_ENABLE`，首次添加 `YEARNING_LOCAL_ADMIN_INITIAL_PASSWORD`（至少 15 个字符、最多 72 字节）。要启用企业登录，再注入 `OIDC_ISSUER` 和 `OIDC_CLIENT_SECRET`。

```toml
[LocalAdmin]
Enable = true
Origin = "https://192.168.2.100:9443"
```

仅第二种方式需要在 `deploy/compose.override.yaml` 加入只读挂载，`Origin` 必须与浏览器实际 HTTPS 入口一致：

```yaml
services:
  yearning:
    volumes:
      - /etc/yearning/conf.toml:/opt/conf.toml:ro
```

## 3. 部署与验收

```bash
docker compose config --quiet
docker compose build
```

也可在 `.env` 指定同一版本的 `FRONTEND_IMAGE`、`YEARNING_IMAGE`、`ENGINE_IMAGE`，用 `docker compose pull` 代替构建。

**仅首次自签时执行**，不要把 `WEB_CERT_MOUNT=rw` 写进 `.env`。签发命令退出后正式容器仍只读挂载证书：

```bash
sudo install -d -m 700 -o 65532 -g 65532 certs
WEB_CERT_MOUNT=rw docker compose run --rm --no-deps frontend -init-cert
docker compose run --rm --no-deps frontend -validate
```

已有证书不会被覆盖，只缺一个文件、证书过期或 IP 不匹配时启动失败。更换 IP、调整有效年数或续签时，先备份并移出旧证书和私钥，再重新签发并更新客户端信任。仅换端口无需重签。

**仅首次空库执行一次**，确认日志显示初始化完成。已初始化的库跳过这条命令：

```bash
docker compose run --rm --no-deps yearning /opt/Yearning install
```

启动三个服务并检查 API：

```bash
docker compose up -d --no-build
docker compose ps
docker compose exec yearning wget -qO- http://127.0.0.1:8000/readyz
docker compose exec yearning wget -qO- http://127.0.0.1:8000/health
```

等待 API 就绪和前端启动，核对 `engine.ok`。访问 `https://192.168.2.100:9443`，验证登录、查询页 WebSocket 和退出。失败时查看 `docker compose logs --tail=100 yearning engine frontend`。

使用 `local_admin` 时，首次登录后改密，删除 `.env` 中的初始密码。仅修改 API 环境变量后执行 `docker compose up -d --no-build --no-deps --force-recreate yearning`。在[平台设置中保存 OIDC](SSO_OIDC.md#在平台设置中管理保留常驻管理员)后执行 `docker compose restart yearning` 生效。

修改入口端口时，更新 `.env` 的 `FRONT_PORT`，清空或同步 `WEB_PUBLIC_URL`。同步已启用的 `[LocalAdmin].Origin`、SSO/OIDC 回调及退出地址和企业平台登记值，然后执行 `docker compose up -d --no-build --force-recreate yearning frontend`，无需重编译。仅 `443` 可在访问地址中省略端口。

## 4. 升级与回退

暂停新变更，等待工单和在线 DDL 完成。备份平台库、配置和密钥，为旧镜像保留独立标签，再准备同版本的三个新镜像。维护窗口执行：

```bash
docker compose stop frontend yearning
docker compose up -d --no-build --force-recreate engine yearning frontend
```

轮换 `RPC_TOKEN` 也须同步替换 API 和引擎。按第 3 节重新验收。回退前确认表结构和队列兼容，恢复配套镜像与配置再执行上述替换步骤。**升级和回退均不执行 `install` 或 `migrate`。**
