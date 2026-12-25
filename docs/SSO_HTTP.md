# 企业平台 SSO 登录（HTTP 协议）

本文用于 SDK / HTTP 登录。标准 OIDC 参见 [OIDC 接入](SSO_OIDC.md)，两种企业登录模式不可同时启用。

企业成员的登录方式为公司统一平台的 HTTP SSO。企业微信由公司门户接入，Yearning 使用《接入指南 · SSO 对接》第 3、6 节的授权码、内省和签名登出协议。成员生命周期与上游接口要求见[统一 SSO 与成员授权](SSO_MEMBERS.md)。

## 注册与网络

1. 向平台管理员申请 `SDK` 模式。取得实际门户地址、应用编码、客户端 ID、密钥及其登出签名标识 `X-SSO-Key-Id`。应用编码和客户端 ID 是两个字段。
2. 登记精确回调 `https://yearning.example.com/sso/callback` 和登出通知 `https://yearning.example.com/sso/backchannel-logout`。将示例地址替换为浏览器实际访问 Yearning 的协议、域名或 IP 和端口。页面与 API 使用同一来源，回调不带 `#`、查询串或额外结尾斜杠。
3. 代理把 `/sso/` 转到当前主实例，保留 Cookie、签名头和原始请求体。避免记录回调查询串、授权头、Cookie 和平台接口报文。平台须能访问通知地址，双方时钟偏差不超过 5 分钟。Yearning 后端需能访问所选环境的 HTTPS 8443 端口。

## 无域名：内网 IP + HTTP

例如浏览器打开 `http://192.168.2.100:8000/#/login`，则在已有 `[SSO]` 段设置以下两项（替换为实际 IP 和端口）：

```toml
AllowHTTP = true
RedirectURI = "http://192.168.2.100:8000/sso/callback"
```

使用 [Docker Compose](DEPLOY_DOCKER.md) 时可在 `deploy/.env` 设置 `SSO_ALLOW_HTTP=true` 和 `SSO_REDIRECT_URI=http://192.168.2.100:8000/sso/callback`。端口使用浏览器访问的前端映射端口，默认 `8000`。使用 [Kubernetes](DEPLOY_K8S.md) 时在 `.runtime/yearning/app.env` 设置同名变量，按部署指南更新 Secret 和主程序。使用示例 NodePort 时，两个登记地址的端口均改为 `30080`。

请平台管理员确认允许 HTTP 和内网 IP，并精确登记：

- 登录回调：`http://192.168.2.100:8000/sso/callback`
- 登出通知：`http://192.168.2.100:8000/sso/backchannel-logout`（平台服务器必须能访问该地址）

该选项仅适用于受控内网联调。HTTP 无传输加密，正式环境使用 HTTPS。SSO 门户和服务端地址仍按平台提供的 HTTPS 地址填写。

## 后端配置

从 `conf.toml.template` 的 `[SSO]` 段开始，或设置下列环境变量。非空环境变量优先，Docker Compose 仅向 `yearning` 服务传递这些变量。修改后重启主程序。默认仅本机回环地址允许 HTTP。

| 配置项 | 环境变量 | 值 |
| --- | --- | --- |
| Enable | SSO_ENABLE | 企业登录设为 `true`；关闭时必须配置常驻本地管理员 |
| BrowserBaseURL | SSO_BROWSER_BASE_URL | 管理员提供的实际浏览器门户地址 |
| ServerBaseURL | SSO_SERVER_BASE_URL | 测试 `https://login-test-sdk.jooanlink.com:8443` 或生产 `https://login-sdk.jooanlink.com:8443`，不附加接口路径 |
| RedirectURI | SSO_REDIRECT_URI | 上面登记的完整回调地址 |
| AllowHTTP | SSO_ALLOW_HTTP | 默认 `false`；开启后仅额外允许 Yearning 使用私有 IP 的 HTTP 回调 |
| AppCode | SSO_APP_CODE | 已审批的应用编码，2～32 位，小写字母开头，仅小写字母、数字及连字符 |
| ClientID | SSO_CLIENT_ID | 平台分配的客户端 ID |
| KeyID | SSO_KEY_ID | 当前密钥标识，必须与通知头一致 |
| 仅环境变量 | SSO_CLIENT_SECRET | 通过服务端密钥管理设施注入，禁止写入仓库、镜像和前端 |
| DisplayName | SSO_DISPLAY_NAME | 可选，登录按钮文字 |
| MinACR | SSO_MIN_ACR | 最低认证强度，默认 `1` |
| Bootstrap.AdminUserIDs | SSO_BOOTSTRAP_ADMIN_IDS | 统一平台正整数 `user_id`；环境变量为逗号分隔，配置文件为整数数组 |

轮转时更新当前密钥与 KeyID。过渡期如需接受旧签名，同时配置 `SSO_PREVIOUS_KEY_ID`（或 `PreviousKeyID`）和 `SSO_PREVIOUS_SECRET`。在平台指定的过渡期结束时移除旧值并重启，旧密钥只用于通知验签。

## 登录和退出行为

- 点击登录按钮或访问 `/sso/login?returnTo=/apply/list`。登录事务有效 10 分钟，使用一次性 state 与 PKCE S256。后端换码并内省，检查应用、平台会话、用户和认证强度。浏览器在 1 分钟内一次性领取本地会话，回到原站内页面。
- 服务端地址、应用编码与 `user_id` 唯一标识身份。成员首次登录自动建档，后续更新姓名、SSO 账号与最后登录时间；同名不合并。默认仅可查询 `test`，其余授权由系统管理员在[成员与授权](USER_GUIDE.md#企业账号授权)维护。不要将未获测试查询权限的人员加入应用范围。
- 平台令牌仅驻留主实例内存。浏览器以 HttpOnly Cookie 和匹配的随机请求值访问 API 和 WebSocket。会话最长 8 小时，重启或主备切换后需要重新登录。单主部署中，登录和通知必须路由至当前主实例，不支持多个独立主实例共享会话。
- 服务端合并 5 秒内的非活动检查，每次请求仍校验本地撤销状态。用户交互可触发活动检查，纯后台轮询不续活。令牌即将到期时串行刷新并重新内省，结果不明确时需要重新登录。平台检查不可用时拒绝请求。
- 主动退出通过 `POST /sso/logout` 校验请求值与签名 Cookie，清除本地关联会话并请求平台退出。若退出未获确认，页面会提示。签名通知按平台 sessionId 使所有关联会话失效，重复、未知会话和有效探活返回 200，验签失败返回 403。

## 管理员初始化与旧表清理

1. 仅使用统一平台提供的数字 `user_id`，不要填企业微信账号或姓名。首次启动前在 `[SSO.Bootstrap]` 设置 `AdminUserIDs = [10001, 10002]`（示例，必须替换），或注入 `SSO_BOOTSTRAP_ADMIN_IDS`。务必核对与 `ServerBaseURL`、`AppCode` 属于同一环境。没有企业管理员且未启用常驻本地管理员时必须提供初始化名单。
2. 指定成员各自在首次成功登录时获得 `system_admin` 并留痕。验证成员授权、退出、重新登录后移除初始化名单。之后重启、再次登录不会恢复已撤销角色。若需紧急恢复，由有权限的主机管理员执行 `Yearning recover-member -user-id <数字ID> -c conf.toml`，仅允许当前应用 15 分钟内完成登录且未被平台停用的成员，操作会写入授权记录。
3. 备份元数据库和旧程序，核对在途任务、指定审批人员、负责人及历史归属。新表不自动继承旧账号的角色；历史工单不改写为新管理员。只有确认接管成功并停止旧版本写入后，才可执行 `Yearning finalize-members -c conf.toml`。清理命令要求当前应用至少一名管理员在最近 15 分钟内登录。仅允许清理空表或仅含原始本地 `admin` 的旧账号表；存在其他旧身份、授权或历史事件时拒绝清理，需先人工完成映射和存档。日常启动不删除这些表，也不使用它们登录。
4. 目前没有上游离线人员状态接口。生产变更实际派发前逐人核验提交、审批和执行者各自的有效会话。退出、超时、服务重启或平台不可用都可能阻止定时执行；请协调参与人登录并核对任务结果，不要盲目重发。

## 环境联调

先在测试平台执行连接检查（有效和错误签名分别应为 200、403）。用普通账号从工单深链接登录，确认回到原页面并检查初始权限。分别验证令牌轮换、后台空闲超时、用户主动退出、管理员强制下线，以及主备切换后重新登录。仅完成平台连接检查不能证明实际业务退出生效。

## 常驻本地管理员

`local_admin` 是唯一允许账号密码登录的系统管理员，独立于 SSO。它不复用旧账号、原密钥或任何企业成员，使用与其他管理员相同的 `system_admin` 授权。成员目录可以查阅身份和授权记录，但不能更改其角色或停用。旧登录身份已注销，仅保留历史审计。普通成员没有本地注册、密码登录或找回密码入口。

### 首次启用与日常登录

1. 在 `[LocalAdmin]` 段设置 `Enable = true`。`Origin = ""` 仅接受 `127.0.0.1:端口` 的回环访问。其他部署需使用明确的 HTTPS 地址，如 `Origin = "https://yearning.example.com"`，不要加路径或结尾斜杠。代理需保留 Host、转发 `/sso/` 和 `/api/`，禁止公网直连后端。不要记录登录或改密请求体。
2. 首次启动通过安全的环境变量注入 `YEARNING_LOCAL_ADMIN_INITIAL_PASSWORD`（至少 15 个字符，最多 72 字节），建档后移除。没有默认密码。初始化与角色授权在同一事务内提交，平台库只保存 bcrypt 哈希。后续重启不会重置密码。统一登录未接入时保持 `[SSO] Enable = false`。两种方式均未配置时拒绝启动。
3. **Windows 托管开发实例**：在 `front` 执行 `pnpm run build`，回仓库根目录首次执行 `./scripts/local-admin.ps1 -Initialize` 生成随机初始密码，使用当前 Windows 用户的 DPAPI 在仓库外加密保存。再执行 `./scripts/deploy-local-dev.ps1 -InitializeLocalAdmin` 完成首次注入。后续正常部署不再传此参数。
4. 在同一 Windows 用户下执行 `./scripts/local-admin.ps1 -Copy`，在本机 `http://127.0.0.1:8000/#/login` 输入 `local_admin`，粘贴初始密码并登录。用完清空剪贴板，勿使用云剪贴板或历史同步。已启用 SSO 时先点「本地管理员登录」。
5. 在「个人资料 → 修改登录密码」设置独立密码并存入密码管理器。修改后须重新登录，原始密码和旧会话立即失效。复制脚本只提供初始密码，不能读取当前密码或重置密码。个人密码不写回脚本或配置。

管理员账号常驻，登录会话有效期 8 小时，重新登录替换上次会话；登录和改密分别限制为每分钟 5 次。要停用本地管理员，请先验证企业管理员可用，然后关闭 `LocalAdmin.Enable` 并重启。关闭不会删除授权历史或重置密码。生产变更仍要求三人分离，派发时独立核验本地会话与其他参与人的企业会话。
