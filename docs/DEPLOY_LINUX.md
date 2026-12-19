# Yearning Linux 部署（二进制 + systemd）

[文档导航](README.md) / [架构说明](engine-refactor/README.md)。本例为单机部署，命令使用 Bash，交叉编译使用 PowerShell。

CentOS / Rocky / Ubuntu，x86_64 或 ARM64。主程序 `Yearning` + 独立审核引擎 `engine`（HTTP）+ MySQL 元数据库，前端已 `go:embed` 进主程序。

> Docker 四容器部署见 [`DEPLOY_DOCKER.md`](./DEPLOY_DOCKER.md)；本地开发见 [`DEVELOPMENT.md`](./DEVELOPMENT.md)。

```
浏览器 → :8000 Yearning（systemd: yearning）──HTTP 127.0.0.1:13307──▶ engine ──▶ 业务数据源及可选控制库
                     └── MySQL :3306（元数据库 utf8mb4）
```

| 组件 | 端口 | 对外 |
|---|---|---|
| Yearning | 8000 | 经 Nginx |
| engine | 13307 | 否，仅本机 |
| MySQL | 3306 | 否，内网/本机 |

---

## 1. 准备

```bash
sudo useradd -r -s /sbin/nologin yearning
sudo mkdir -p /opt/yearning && sudo chown -R yearning:yearning /opt/yearning
sudo timedatectl set-timezone Asia/Shanghai      # 时区错会导致定时执行/工单时间偏移

# 只放行 80/443；必须直连 8000 时再加 8000/tcp
sudo firewall-cmd --permanent --add-service=http --add-service=https && sudo firewall-cmd --reload
```

## 2. MySQL 元数据库

示例使用 MySQL 8.0、utf8mb4 及平台库专用账号。按实际来源限制主机，替换口令占位符。运行前确认账号具备初始化和升级所需权限。

```sql
CREATE DATABASE `Yearning_go` DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_general_ci;
CREATE USER 'yearning'@'127.0.0.1' IDENTIFIED BY '<独立随机口令>';
GRANT ALL PRIVILEGES ON `Yearning_go`.* TO 'yearning'@'127.0.0.1';
```

业务库账号另建（查询用只读号、执行用带 DDL/DML 的号），不要复用 root。

## 3. 编译

从干净的仓库根目录构建，使用 Go 1.27.4、Node.js 24 和项目声明的 pnpm 版本。先把页面同步到 Go 内嵌目录，Windows 可按[开发指南](DEVELOPMENT.md)准备。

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

确认两份产物都已生成。以下安装步骤仅用于首次部署；升级前先按第 9 节停服。

```bash
sudo mv /tmp/Yearning /tmp/engine /opt/yearning/
sudo chmod 755 /opt/yearning/Yearning /opt/yearning/engine
sudo chown yearning:yearning /opt/yearning/Yearning /opt/yearning/engine
```

## 4. 配置 `conf.toml`

```bash
sudo cp -n /path/to/repo/conf.toml.template /opt/yearning/conf.toml
sudo chmod 600 /opt/yearning/conf.toml && sudo chown yearning:yearning /opt/yearning/conf.toml
```

```toml
[Mysql]
Db = "Yearning_go"
Host = "127.0.0.1"
Port = "3306"
User = "yearning"
Password = "强口令"

[General]
SecretKey = "openssl rand -base64 32 的输出"
RpcAddr = "127.0.0.1:13307"   # 必须与 engine -addr 一致
LogLevel = "info"
Lang = "zh_CN"

[Oidc]
Enable = false
```

- 用 `openssl rand -base64 32` 生成独立随机 `SecretKey`，不要使用模板值。
- **投产后不要更换**：换了全员掉线，且已保存的数据源口令无法解密。

敏感项走环境变量更安全（优先级高于配置文件）：`SECRET_KEY`、`Y_LANG`、`MYSQL_USER` / `MYSQL_PASSWORD` / `MYSQL_ADDR`（`host:port`）/ `MYSQL_DB`、`RPC_ADDR` / `RPC_TOKEN`（引擎地址与共享令牌）、`IS_DOCKER`（非空时跳过 install 的交互确认）。

```bash
sudo -u yearning touch /opt/yearning/yearning.env
sudo chmod 600 /opt/yearning/yearning.env
# 写入 SECRET_KEY=... 与 Y_LANG=zh_CN
```

如使用环境文件，主程序的 `yearning.env` 不会自动注入手工命令。下例假设配置文件本身完整；若使用环境覆盖，请为一次性命令注入同一组配置，尤其是平台库地址和密钥。引擎另用 `engine.env`，按需设置 `ENGINE_AUTH_TOKEN`、`ENGINE_GOVERNANCE_DSN` 及成对的 `ENGINE_OSC_DSN` / `ENGINE_OSC_KEY`，不要传入主程序密钥。见[引擎说明](../engine/README.md)。

## 5. 初始化（仅首次空库）

```bash
sudo -u yearning /opt/yearning/Yearning install -c /opt/yearning/conf.toml
# 会问「是否已将数据库字符集设置为UTF8/UTF8MB4?」，确认后输入 y
# 无人值守：sudo -u yearning IS_DOCKER=is_docker /opt/yearning/Yearning install -c ...
```

初始账号 `admin` / `Yearning_admin`，**登录后立即修改**。已初始化的库不要再执行 install。

## 6. systemd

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

## 7. Nginx + HTTPS

```nginx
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

    location / {
        proxy_pass http://yearning_backend;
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

启用企业 SSO 时配置 `[Oidc].Issuer`、客户端凭据和对外回调地址（如 `https://sql.example.com/oidc/_token-login`），详见 [OIDC 接入指南](SSO_OIDC.md)。若想前后端分离（Nginx 托管 `front/dist`、后端只做 API），参考 `docker/nginx/frontend.conf`，并在 `src/service/dist/` 放占位页以通过编译。

## 8. 上线后

修改初始密码，添加隔离测试数据源，区分查询和变更账号。设置权限组、规则和审批流，验证提单、审批、执行及查询审计。按需配置[助手 Provider 与预算](assistant-implementation.md)，只开放所需网络出口。

## 9. 运维

| 操作 | 命令 |
|---|---|
| 停服 | 排空后先 `sudo systemctl stop yearning`，再 `sudo systemctl stop yearning-engine` |
| 日志 | `journalctl -u yearning -n 200 --no-pager` |
| 重置 admin | `sudo -u yearning /opt/yearning/Yearning reset_super -c /opt/yearning/conf.toml` |
| 备份 | `mysqldump -uyearning -p --single-transaction --default-character-set=utf8mb4 Yearning_go > y_$(date +%F).sql` |

升级前停止新派发，等待工单与 OSC 完成，按上表停服。备份平台库、控制库、配置和密钥；同时替换内嵌新前端的主程序与匹配引擎，先启动引擎再启动主程序，按第 6 节核验。持锁主程序自动升级表结构，不重复初始化或例行运行 `migrate`。回退时先确认表结构和队列兼容，未知结果必须核对目标库，不能重放。

安全清单：`conf.toml` / `yearning.env` / `engine.env` 600 且不入仓；改默认密码 + RBAC 最小权限；3306 与 13307 不对外；对外只开 443；定期备份并单独保管密钥。

## 10. 故障排查

| 现象 | 处理 |
|---|---|
| 秒退，日志 `SecretKey 强度不足或仍是模板示例值` | 换成 `openssl rand -base64 32` 的结果，或注入 `SECRET_KEY` |
| `dial tcp 127.0.0.1:3306: connection refused` | MySQL 未起 / `bind-address` 只监听本机 / 防火墙 |
| `Access denied for user` | 账号口令或库权限不对 |
| 初始化后中文乱码 | 检查库、表及连接字符集与排序规则。已有数据先备份，在隔离副本验证转换，不重复安装 |
| 页面白屏 | 编译时用的是占位 `src/service/dist/index.html`，重新构建前端并重编译 |
| 检测/执行/查询报引擎连接错误 | engine 未起，或 `RpcAddr` 与 `engine -addr` 不一致 |
| Nginx 502 | 主程序没监听 8000；先 `curl -I http://127.0.0.1:8000/` |
| 上传 413 | `client_max_body_size` 太小 |
| AI 助手无回复 | 模型配置/出网问题，或未对 `/api/v4/ai-assistant/sessions/{session_id}/messages` 关缓冲 |
| 定时执行时间不对 | 核对主程序、数据库时区与预期调度时间 |
| 登录后 `/api/v2` 全 401 | `SecretKey` 被更换，旧 token 失效，重新登录 |

## 附录

| CLI | 作用 |
|---|---|
| `Yearning install -c conf.toml` | 初始化建表 + 初始账号（仅首次） |
| `Yearning run -c conf.toml -p 8000` | 启动 |
| `Yearning migrate -c conf.toml` | 破坏性结构修复（先备份） |
| `Yearning reset_super -c conf.toml` | 重置 admin 为 `Yearning_admin` |

| 默认值 | |
|---|---|
| Web 端口 / 引擎端口 | `8000` / `13307`（仅本机） |
| 元数据库 | `Yearning_go` |
| 初始账号 | `admin` / `Yearning_admin` |
