# Yearning Linux 部署（二进制 + systemd）

[文档导航](README.md) / [架构说明](engine-refactor/README.md)。本例为单机部署，命令使用 Bash，交叉编译使用 PowerShell。

适用于 x86_64 或 ARM64 Linux 主机。Nginx 转发到内嵌前端的 Yearning（8000），Yearning 通过 `127.0.0.1:13307` 调用审核引擎。引擎端口仅监听本机。

其他方式：[Docker Compose](DEPLOY_DOCKER.md) · [Kubernetes](DEPLOY_K8S.md) · [本地开发](DEVELOPMENT.md)。

## 1. 准备

```bash
sudo useradd -r -s /sbin/nologin yearning
sudo mkdir -p /opt/yearning && sudo chown -R yearning:yearning /opt/yearning
```

按环境确认时区和防火墙策略。对外提供 HTTPS 时开放 443；如需 HTTP 跳转，再开放 80。部署前取得已有平台库的地址、库名和应用账号，确认该账号可维护 Yearning 表结构。

## 2. 编译

从干净的仓库根目录构建。按[开发指南](DEVELOPMENT.md#准备配置和页面)准备工具链和内嵌页面，Bash 示例：

```bash
(cd front && pnpm install --frozen-lockfile && pnpm build) &&
  mkdir -p src/service/dist && cp -R front/dist/. src/service/dist/
```

**Windows 交叉编译后上传**（无需服务器装 Go）：

```powershell
# 从仓库根目录执行
$env:GOOS="linux"; $env:GOARCH="amd64"; $env:CGO_ENABLED="0"
go build -trimpath -ldflags "-s -w" -o dist\Yearning .
cd engine
go build -trimpath -ldflags "-s -w" -o ..\dist\engine ./cmd\engine
cd ..
```

```powershell
scp dist\Yearning dist\engine deploy@<服务器IP>:/tmp/
```

**Linux 直接编译**（从仓库根目录开始，目标架构与构建机一致）：

```bash
CGO_ENABLED=0 go build -trimpath -o /tmp/Yearning .
(cd engine && CGO_ENABLED=0 go build -trimpath -o /tmp/engine ./cmd/engine)
```

确认两份产物都已生成。以下安装步骤仅用于首次部署；升级前先按第 8 节停服。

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

环境变量优先于配置文件。使用 `MYSQL_USER` 时还需同时提供 `MYSQL_PASSWORD`、`MYSQL_ADDR`（`主机:端口`）和 `MYSQL_DB`。启用引擎认证时，主程序 `RPC_TOKEN` 和引擎 `ENGINE_AUTH_TOKEN` 必须相同。企业登录见[平台 SSO](SSO_HTTP.md)或[标准 OIDC](SSO_OIDC.md)。

```bash
sudo -u yearning touch /opt/yearning/yearning.env
sudo chmod 600 /opt/yearning/yearning.env
# 写入 SECRET_KEY=... 与 Y_LANG=zh_CN
```

如使用环境文件，主程序的 `yearning.env` 不会自动注入手工命令。下例假设配置文件本身完整；若使用环境覆盖，请为一次性命令注入同一组配置，尤其是平台库地址和密钥。引擎另用 `engine.env`，按需设置 `ENGINE_AUTH_TOKEN`、`ENGINE_GOVERNANCE_DSN` 及成对的 `ENGINE_OSC_DSN` / `ENGINE_OSC_KEY`，不要传入主程序密钥。见[引擎说明](../engine/README.md)。

## 4. 初始化（仅首次空库）

```bash
sudo -u yearning /opt/yearning/Yearning install -c /opt/yearning/conf.toml
# 会问「是否已将数据库字符集设置为UTF8/UTF8MB4?」，确认后输入 y
# 无人值守时可设置 IS_DOCKER=is_docker 跳过确认。
```

初始账号 `admin` / `Yearning_admin`，**登录后立即修改**。已初始化的库不要再执行 install。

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

确认 `engine.ok` 为 true，再验证静态资源、查询及工单。`/readyz` 只说明主实例就绪。跨主机单主多备要求同一可写 MySQL 会话锁和按就绪路由的负载均衡，不能简单复制本机 Nginx 配置。详见[切换条件](DEPLOY_K8S.md#51-可选单主多备自动接管)。

## 6. Nginx + HTTPS

```nginx
# 放在 http 上下文中；若已定义同名 map，复用现有定义。
map $http_upgrade $connection_upgrade {
    default upgrade;
    '' close;
}

upstream yearning_backend { server 127.0.0.1:8000; keepalive 32; }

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
        proxy_pass http://yearning_backend;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header Connection "";
        proxy_buffering off;
        proxy_cache off;
        gzip off;
        proxy_read_timeout 3600s;
    }

    location = /sso/callback {
        access_log off;
        proxy_pass http://yearning_backend;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-Proto $scheme;
    }

    location / {
        proxy_pass http://yearning_backend;
        proxy_http_version 1.1;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection $connection_upgrade;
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

企业平台登录按 [SSO 接入指南](SSO_HTTP.md)配置 `[SSO]` 和服务端环境变量；标准协议见 [OIDC 接入指南](SSO_OIDC.md)。若想前后端分离（Nginx 托管 `front/dist`、后端只做 API），参考 `docker/nginx/frontend.conf`，并在 `src/service/dist/` 放占位页以通过编译。

## 7. 上线后

修改初始密码，添加隔离测试数据源，区分查询和变更账号。设置权限组、规则和审批流，验证提单、审批、执行及查询审计。按需配置[助手 Provider 与预算](assistant-implementation.md)，只开放所需网络出口。

## 8. 运维

| 操作 | 命令 |
|---|---|
| 停服 | 排空后先 `sudo systemctl stop yearning`，再 `sudo systemctl stop yearning-engine` |
| 日志 | `journalctl -u yearning -n 200 --no-pager` |
| 重置 admin 为 `Yearning_admin` | `sudo -u yearning /opt/yearning/Yearning reset_super -c /opt/yearning/conf.toml` |

升级前停止新派发，等待工单与 OSC 完成，按上表停服。备份平台库、控制库、配置和密钥；同时替换内嵌新前端的主程序与匹配引擎，先启动引擎再启动主程序，按第 5 节核验。持锁主程序自动升级表结构，不重复初始化或例行运行 `migrate`。回退时先确认表结构和队列兼容，未知结果必须核对目标库，不能重放。

配置及密钥文件权限设为 `600`，单独保管备份。仅向用户开放前端入口，引擎端口保持内网隔离。

## 9. 故障排查

| 现象 | 处理 |
|---|---|
| 秒退，日志 `SecretKey 强度不足或仍是模板示例值` | 换成 `openssl rand -base64 32` 的结果，或注入 `SECRET_KEY` |
| `Access denied for user` | 账号口令或库权限不对 |
| 页面白屏 | 编译时用的是占位 `src/service/dist/index.html`，重新构建前端并重编译 |
| 检测/执行/查询报引擎连接错误 | engine 未起，或 `RpcAddr` 与 `engine -addr` 不一致 |
| Nginx 502 | 主程序没监听 8000；先 `curl -I http://127.0.0.1:8000/` |
| 上传 413 | `client_max_body_size` 太小 |
| AI 助手无回复 | 模型配置/出网问题，或未对 `/api/v4/ai-assistant/sessions/{session_id}/messages` 关缓冲 |
| 定时执行时间不对 | 核对主程序、数据库时区与预期调度时间 |
| 登录后 `/api/v2` 全 401 | `SecretKey` 被更换，旧 token 失效，重新登录 |
