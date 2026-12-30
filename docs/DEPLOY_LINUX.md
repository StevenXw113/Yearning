# Linux 单机部署（systemd）

内网仅开放 Echo Web 配置的 HTTPS 端口（示例 `9443`）。API 与引擎分别监听本机 `8000`、`13307`，无需域名或 Nginx。以下 Bash 命令从仓库根目录执行。已有实例先看[升级与回退](#升级与回退)。

## 1. 构建同版本程序和页面

在目标架构的 Linux 上按[开发指南](DEVELOPMENT.md)准备 Go、Node.js 和 pnpm。

```bash
mkdir -p .runtime/release
(cd front && pnpm install --frozen-lockfile && pnpm run build)
CGO_ENABLED=0 go build -trimpath -o .runtime/release/Yearning .
CGO_ENABLED=0 go build -C engine -trimpath -o ../.runtime/release/engine ./cmd/engine
CGO_ENABLED=0 go build -C web -trimpath -o ../.runtime/release/yearning-web ./cmd/web
```

## 2. 安装文件

仅首次安装执行，避免覆盖已有配置。Web 账号只能读取页面和证书，不能读取 API 密钥。

```bash
sudo useradd -r -U -s /sbin/nologin yearning
sudo useradd -r -U -s /sbin/nologin yearning-web
sudo install -d -m 755 /opt/yearning/web/dist
sudo install -m 755 .runtime/release/{Yearning,engine,yearning-web} /opt/yearning/
sudo cp -R front/dist/. /opt/yearning/web/dist/
sudo install -m 644 web/web.toml.template /opt/yearning/web/web.toml
sudo install -m 640 -g yearning conf.toml.template /opt/yearning/conf.toml
sudo install -m 600 /dev/null /opt/yearning/yearning.env
sudo install -m 600 /dev/null /opt/yearning/engine.env
```

## 3. 配置服务与登录

使用 `sudoedit` 编辑 `/opt/yearning/` 下的文件。示例入口为 `https://192.168.2.100:9443`，替换为实际地址，非 443 需带端口。

| 文件 | 配置 |
| --- | --- |
| [conf.toml](../conf.toml.template) | `[Mysql]` 填已有 utf8mb4 平台库及可维护表结构的账号。`[General]` 保留 `RpcAddr = "127.0.0.1:13307"`，分别用 `openssl rand -hex 32` 生成 `SecretKey` 和 `RpcToken`。 |
| `engine.env` | `ENGINE_AUTH_TOKEN` 与 `RpcToken` 一致。在线 DDL 另按[引擎说明](../engine/README.md)配置。 |
| `yearning.env` | 每行 `KEY=value`。设置 `YEARNING_BIND_IP=127.0.0.1`，仅向 API 注入登录环境变量。 |

**没有默认密码。** 建议在已有 `[LocalAdmin]` 段设 `Enable = true`、`Origin = "https://192.168.2.100:9443"`。首次在 `yearning.env` 注入 `YEARNING_LOCAL_ADMIN_INITIAL_PASSWORD`（至少 15 个字符、最多 72 字节）。

接入 [OIDC](SSO_OIDC.md) 时，保留模板中 `[OIDC]` 和 `[SSO]` 的关闭状态。在 `yearning.env` 选择一种方式：

- **平台管理**：保留常驻管理员，留空 `OIDC_ENABLE`，注入 `OIDC_ISSUER` 和 `OIDC_CLIENT_SECRET`。登录后在「平台设置 → OIDC Provider」配置。
- **部署管理**：设 `OIDC_ENABLE=true` 并填齐 OIDC 环境变量。未保留常驻管理员时，首次启动前必须指定 `OIDC_ADMIN_SUBJECTS`。

## 4. 初始化空库

仅首次空库执行。确认字符集后输入 `y`，检查初始化完成提示。此命令直接读取 `conf.toml`，不会加载 systemd 环境文件。

```bash
sudo -u yearning /opt/yearning/Yearning install -c /opt/yearning/conf.toml
```

## 5. 启动引擎和 API

```bash
sudo tee /etc/systemd/system/yearning-engine.service >/dev/null <<'EOF'
[Unit]
Description=Yearning SQL Audit Engine
After=network.target

[Service]
User=yearning
Group=yearning
WorkingDirectory=/opt/yearning
EnvironmentFile=/opt/yearning/engine.env
ExecStart=/opt/yearning/engine -addr 127.0.0.1:13307
TimeoutStopSec=60
Restart=always
RestartSec=3
LimitNOFILE=65536

[Install]
WantedBy=multi-user.target
EOF

sudo tee /etc/systemd/system/yearning.service >/dev/null <<'EOF'
[Unit]
Description=Yearning
After=network.target yearning-engine.service
Wants=yearning-engine.service

[Service]
User=yearning
Group=yearning
WorkingDirectory=/opt/yearning
EnvironmentFile=/opt/yearning/yearning.env
ExecStart=/opt/yearning/Yearning run -c /opt/yearning/conf.toml -p 8000
TimeoutStopSec=60
Restart=always
RestartSec=5
LimitNOFILE=65536

[Install]
WantedBy=multi-user.target
EOF

sudo systemctl daemon-reload
sudo systemctl enable --now yearning-engine yearning
```

等待 `/readyz` 返回 200，再检查 `/health` 的 `engine.ok`。启动失败查看 `sudo journalctl -u yearning -u yearning-engine -n 100 --no-pager`。

```bash
curl -fsS http://127.0.0.1:13307/healthz
curl -fsS http://127.0.0.1:8000/readyz
curl -fsS http://127.0.0.1:8000/health
```

## 6. Echo Web

配置文件为 `/opt/yearning/web/web.toml`。`Listen` 填写内网 IP 和端口，`PublicURL` 留空即可直接访问 `https://IP:端口`。若监听 `:8443`、`0.0.0.0:8443` 或做端口映射，须显式填写实际 `PublicURL`。环境变量 `WEB_PUBLIC_URL` 优先。

```bash
sudoedit /opt/yearning/web/web.toml
```

修改[模板](../web/web.toml.template)中的以下字段，保留其他设置，不重复添加配置段：

```toml
[Server]
Listen = "192.168.2.100:9443"
PublicURL = ""
StaticDir = "/opt/yearning/web/dist"

[HTTPS]
SelfSignedYears = 10
CertFile = "/etc/yearning-web/tls.crt"
KeyFile = "/etc/yearning-web/tls.key"

[Backend]
URL = "http://127.0.0.1:8000"
```

**证书二选一**。证书目录必须在 `StaticDir` 之外，终端和 SSO 须信任证书。自签证书只分发 `tls.crt`，不要分发私钥。

- **自签**：`SelfSignedYears` 为整数 `1`～`10`。直接运行 Web 时，若证书和私钥都不存在且目录可写，首次启动自动签发。下方 systemd 服务只读运行，需先签发：

```bash
sudo install -d -m 700 -o yearning-web -g yearning-web /etc/yearning-web
sudo -u yearning-web /opt/yearning/yearning-web -config /opt/yearning/web/web.toml -init-cert
```

- **外部证书**：设 `SelfSignedYears = 0`（默认），使用包含入口 IP SAN 的证书链：

```bash
sudo install -d -m 750 -g yearning-web /etc/yearning-web
sudo install -m 640 -g yearning-web /secure/tls.crt /secure/tls.key /etc/yearning-web/
```

已有证书不会被覆盖。修改年限只影响下次签发。更换 IP 或续签时先备份并移出原证书和私钥，重新签发并更新信任。仅改端口不必重签：同步 `[LocalAdmin].Origin`、已启用的企业登录回调和退出地址后，重启 Web 及配置有变动的 API。

```bash
sudo tee /etc/systemd/system/yearning-web.service >/dev/null <<'EOF'
[Unit]
Description=Yearning Echo HTTPS
After=network-online.target yearning.service
[Service]
User=yearning-web
Group=yearning-web
WorkingDirectory=/opt/yearning/web
ExecStartPre=/opt/yearning/yearning-web -validate
ExecStart=/opt/yearning/yearning-web
AmbientCapabilities=CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
NoNewPrivileges=yes
ProtectSystem=strict
Restart=on-failure
TimeoutStopSec=20
[Install]
WantedBy=multi-user.target
EOF
sudo systemctl daemon-reload
sudo systemctl enable --now yearning-web
sudo -u yearning-web /opt/yearning/yearning-web -config /opt/yearning/web/web.toml -check
sudo -u yearning-web curl --cacert /etc/yearning-web/tls.crt -fsS https://192.168.2.100:9443/sso/state
```

访问 `https://192.168.2.100:9443`，验证登录、查询页 WebSocket 和退出。使用 `local_admin` 时，首次登录后改密，从 `yearning.env` 移除初始密码。更新环境文件或保存 OIDC 配置后重启 `yearning.service`。

## 升级与回退

1. 按第 1 节构建新版。保留原程序、页面、配置和密钥，备份平台库和控制库。**沿用原 `SecretKey`**，否则已有数据源密码无法解密。
2. 暂停新变更，等待工单与在线 DDL 完成，依次停止 Web、API、引擎。
3. 替换三个程序和整套 `web/dist/`，不要覆盖配置。依次启动引擎、API、Web，重复第 5、6 节验收。
4. 持锁主实例会升级表结构。回退前确认旧版兼容表结构和队列，再恢复配套版本。**不要例行运行 `install` 或 `migrate`，未知执行结果先核对，不重放。**
