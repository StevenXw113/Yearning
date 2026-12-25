# Yearning Linux 部署（二进制 + systemd）

[文档导航](README.md) / [架构说明](engine-refactor/README.md)。本例为单机部署，命令使用 Bash，交叉编译使用 PowerShell。

适用于 x86_64 或 ARM64 Linux 主机。独立 Echo Web 通过 HTTPS 提供独立构建的前端并反代 Yearning API（8000），Yearning 通过 `127.0.0.1:13307` 调用审核引擎。引擎端口仅监听本机。

其他方式：[Docker Compose](DEPLOY_DOCKER.md) · [Kubernetes](DEPLOY_K8S.md) · [本地开发](DEVELOPMENT.md)。

## 1. 准备

```bash
sudo useradd -r -s /sbin/nologin yearning
sudo mkdir -p /opt/yearning && sudo chown -R yearning:yearning /opt/yearning
```

按环境确认时区和防火墙策略。对外提供 HTTPS 时开放 443；如需 HTTP 跳转，再开放 80。部署前取得已有平台库的地址、库名和应用账号，确认该账号可维护 Yearning 表结构。

## 2. 编译

从干净的仓库根目录构建。按[开发指南](DEVELOPMENT.md#准备配置和页面)准备工具链和独立页面，Bash 示例：

```bash
(cd front && pnpm install --frozen-lockfile && pnpm build)
```

**Windows 交叉编译后上传**（无需服务器装 Go）：

```powershell
# 从仓库根目录执行
$env:GOOS="linux"; $env:GOARCH="amd64"; $env:CGO_ENABLED="0"
go build -trimpath -ldflags "-s -w" -o dist\Yearning .
go build -C web -trimpath -o ..\dist\yearning-web ./cmd/web
cd engine
go build -trimpath -ldflags "-s -w" -o ..\dist\engine ./cmd\engine
cd ..
```

```powershell
scp dist\Yearning dist\engine dist\yearning-web deploy@<服务器IP>:/tmp/
```

**Linux 直接编译**（从仓库根目录开始，目标架构与构建机一致）：

```bash
CGO_ENABLED=0 go build -trimpath -o /tmp/Yearning .
CGO_ENABLED=0 go build -C web -trimpath -o /tmp/yearning-web ./cmd/web
(cd engine && CGO_ENABLED=0 go build -trimpath -o /tmp/engine ./cmd/engine)
```

确认三份二进制产物都已生成。以下安装步骤仅用于首次部署；升级前先按第 8 节停服。

```bash
sudo mv /tmp/Yearning /tmp/engine /opt/yearning/
sudo chmod 755 /opt/yearning/Yearning /opt/yearning/engine
sudo chown yearning:yearning /opt/yearning/Yearning /opt/yearning/engine
```

## 3. 配置 `conf.toml`

```bash
sudo cp -n /path/to/repo/conf.toml.template /opt/yearning/conf.toml
sudo chmod 600 /opt/yearning/conf.toml && sudo chown yearning:yearning /opt/yearning/conf.toml
```

在[配置模板](../conf.toml.template)的 `[Mysql]` 填写已有平台库连接。`[General].RpcAddr` 与引擎监听地址保持一致。首次部署用 `openssl rand -base64 32` 生成 `SecretKey`，升级时沿用原值，否则已有会话失效且无法解密数据源口令。

环境变量优先于配置文件。使用 `MYSQL_USER` 时还需同时提供 `MYSQL_PASSWORD`、`MYSQL_ADDR`（`主机:端口`）和 `MYSQL_DB`。启用引擎认证时，主程序 `RPC_TOKEN` 和引擎 `ENGINE_AUTH_TOKEN` 必须相同。企业登录见[平台 SSO](SSO_HTTP.md)。

```bash
sudo -u yearning touch /opt/yearning/yearning.env
sudo chmod 600 /opt/yearning/yearning.env
# 写入 SECRET_KEY=...、Y_LANG=zh_CN 与 YEARNING_BIND_IP=127.0.0.1
```

如使用环境文件，主程序的 `yearning.env` 不会自动注入手工命令。下例假设配置文件本身完整；若使用环境覆盖，请为一次性命令注入同一组配置，尤其是平台库地址和密钥。引擎另用 `engine.env`，按需设置 `ENGINE_AUTH_TOKEN`、`ENGINE_GOVERNANCE_DSN` 及成对的 `ENGINE_OSC_DSN` / `ENGINE_OSC_KEY`，不要传入主程序密钥。见[引擎说明](../engine/README.md)。

## 4. 初始化（仅首次空库）

```bash
sudo -u yearning /opt/yearning/Yearning install -c /opt/yearning/conf.toml
# 会问「是否已将数据库字符集设置为UTF8/UTF8MB4?」，确认后输入 y
# 无人值守时可设置 IS_DOCKER=is_docker 跳过确认。
```

首次启动须配置[统一 SSO 与首批管理员](SSO_HTTP.md)或[常驻本地管理员](SSO_HTTP.md#常驻本地管理员)，没有内置密码。已初始化的库不要再执行 install。

## 5. systemd

```bash
sudo tee /etc/systemd/system/yearning-engine.service >/dev/null <<'EOF'
[Unit]
Description=Yearning SQL Audit Engine
After=network.target

[Service]
Type=simple
User=yearning
Group=yearning
WorkingDirectory=/opt/yearning
EnvironmentFile=-/opt/yearning/engine.env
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
Type=simple
User=yearning
Group=yearning
WorkingDirectory=/opt/yearning
EnvironmentFile=-/opt/yearning/yearning.env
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
journalctl -u yearning -u yearning-engine -n 100 --no-pager  # 主程序就绪日志：primary ready
```

在服务器上依次检查：

```bash
curl -fsS http://127.0.0.1:8000/livez
curl -fsS http://127.0.0.1:8000/readyz
curl -fsS http://127.0.0.1:8000/health
curl -fsS http://127.0.0.1:13307/healthz
```

确认 `engine.ok` 为 true，再验证静态资源、查询及工单。`/readyz` 只说明主实例就绪。跨主机单主多备要求同一可写 MySQL 会话锁和按就绪路由的负载均衡，不能简单复制本机 Web 配置。详见[切换条件](DEPLOY_K8S.md#51-可选单主多备自动接管)。

## 6. Echo Web

单机仅对内网开放固定 IP 的 443，API 与引擎监听回环。将独立的 `front/dist/`、[配置模板](../web/web.toml.template) 和企业 CA 签发的 IP SAN 证书部署到以下路径，证书和私钥必须放在静态目录之外。以下 IP 仅示例。

```bash
sudo useradd -r -s /sbin/nologin yearning-web
sudo install -m 755 /tmp/yearning-web /opt/yearning/yearning-web
sudo install -d -m 755 /opt/yearning/web/dist
sudo cp -R front/dist/. /opt/yearning/web/dist/
sudo install -m 644 web/web.toml.template /opt/yearning/web/web.toml
```

修改 `/opt/yearning/web/web.toml`，保留模板的其余项，不能重复声明表：

```toml
[Server]
Listen = "192.168.10.20:443"
PublicURL = "https://192.168.10.20"
StaticDir = "/opt/yearning/web/dist"

[HTTPS]
CertFile = "/etc/yearning-web/tls.crt"
KeyFile = "/etc/yearning-web/tls.key"

[Backend]
URL = "http://127.0.0.1:8000"
```

限制私钥为 `root:yearning-web`、`0640`，确保 Web 用户可读取证书和页面，不能读取 API 配置和密钥。证书每分钟检查并热加载，校验密钥配对、有效期和访问地址；更新失败保留原证书。系统信任链仍需单独验证。保留 15 秒排空时间，升级前结束活动的长连接。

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
curl -fsS https://192.168.10.20/sso/state
```

企业平台登录按 [OIDC 接入指南](SSO_OIDC.md)配置；先确认企业 IdP 允许登记内网 IP。示例回调为 `https://192.168.10.20/sso/callback`。若启用常驻管理员，设置 `[LocalAdmin].Origin = "https://192.168.10.20"`；该配置只包含协议和地址，不能带路径。入口使用非默认 HTTPS 端口时，前端访问地址、OIDC 登记和 `Origin` 都要带同一个端口。

## 7. 上线后

修改初始密码，添加隔离测试数据源，区分查询和变更账号。设置用户角色、规则和审批流，验证提单、审批、执行及查询审计。按需配置[助手 Provider 与预算](assistant-implementation.md)，只开放所需网络出口。

## 8. 运维

| 操作 | 命令 |
|---|---|
| 停服 | 排空后先 `sudo systemctl stop yearning-web yearning`，再 `sudo systemctl stop yearning-engine` |
| 日志 | `journalctl -u yearning -n 200 --no-pager` |
| 恢复已验证的管理员 | 参见[管理员恢复](SSO_HTTP.md#管理员初始化与旧表清理) |

升级前停止新派发，等待工单与 OSC 完成，按上表停服。备份平台库、控制库、配置和密钥；分别发布 Web、前端静态文件、主程序与匹配引擎，依次启动引擎、主程序和 Web，按第 5 节核验。持锁主程序自动升级表结构，不重复初始化或例行运行 `migrate`。回退时先确认表结构和队列兼容，未知结果必须核对目标库，不能重放。

配置及密钥文件权限设为 `600`，单独保管备份。仅向用户开放前端入口，引擎端口保持内网隔离。

## 9. 故障排查

| 现象 | 处理 |
|---|---|
| 秒退，日志 `SecretKey 强度不足或仍是模板示例值` | 换成 `openssl rand -base64 32` 的结果，或注入 `SECRET_KEY` |
| `Access denied for user` | 账号口令或库权限不对 |
| 页面白屏 | 检查 Web 的 StaticDir、index.html 和 assets 是否匹配 |
| 检测/执行/查询报引擎连接错误 | engine 未起，或 `RpcAddr` 与 `engine -addr` 不一致 |
| Echo 502 | 主程序没监听 8000；先 `curl -fsS http://127.0.0.1:8000/readyz` |
| 上传 413 | `Security.MaxBodyMiB` 太小 |
| AI 助手无回复 | 模型配置/出网问题，或未对 `/api/v4/ai-assistant/sessions/{session_id}/messages` 关缓冲 |
| 定时执行时间不对 | 核对主程序、数据库时区与预期调度时间 |
| 登录后 `/api/v2` 全 401 | `SecretKey` 被更换，旧 token 失效，重新登录 |
