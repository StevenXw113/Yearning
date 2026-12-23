# 企业平台 SSO 登录（HTTP 协议）

适用于《接入指南 · SSO 对接》第 3、6 节的授权码、内省和签名登出协议。普通 Keycloak、Entra ID 等使用 [OIDC 配置](SSO_OIDC.md)。两种入口可以同时启用，初始均关闭，密码登录仍可用。

## 注册与网络

1. 向平台管理员申请 `SDK` 模式；同一平台注册应用同时接入标准 OIDC 时选 `HYBRID`。取得实际门户地址、应用编码、客户端 ID、密钥及其登出签名标识 `X-SSO-Key-Id`。应用编码和客户端 ID 是两个字段。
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
| Enable | SSO_ENABLE | `true` 开启登录入口 |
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
| DisableAutoCreate | SSO_DISABLE_AUTO_CREATE | 默认 `false`；为 `true` 时只允许已绑定账号 |

轮转时更新当前密钥与 KeyID。过渡期如需接受旧签名，同时配置 `SSO_PREVIOUS_KEY_ID`（或 `PreviousKeyID`）和 `SSO_PREVIOUS_SECRET`。在平台指定的过渡期结束时移除旧值并重启，旧密钥只用于通知验签。

## 登录和退出行为

- 点击登录按钮或访问 `/sso/login?returnTo=/apply/list`。登录事务有效 10 分钟，使用一次性 state 与 PKCE S256。后端换码并内省，检查应用、平台会话、用户和认证强度。浏览器在 1 分钟内一次性领取本地会话，回到原站内页面。
- 使用服务端地址、应用编码和平台 `user_id` 作为稳定身份，复用 `oidc_identity` 字段并隔离两种协议。首次登录可自动创建无数据源权限的普通账号；同名账号不会自动合并，也不会自动创建超级管理员。账号冲突时请管理员处理用户名，再重新登录。授权步骤见[企业账号授权](USER_GUIDE.md#企业账号授权)。
- 平台令牌仅驻留主实例内存。浏览器以 HttpOnly Cookie 和匹配的随机请求值访问 API 和 WebSocket。会话最长 8 小时，重启或主备切换后需要重新登录。单主部署中，登录和通知必须路由至当前主实例，不支持多个独立主实例共享会话。
- 服务端合并 5 秒内的非活动检查，每次请求仍校验本地撤销状态。用户交互可触发活动检查，纯后台轮询不续活。令牌即将到期时串行刷新并重新内省，结果不明确时需要重新登录。平台检查不可用时拒绝请求。
- 主动退出通过 `POST /sso/logout` 校验请求值与签名 Cookie，清除本地关联会话并请求平台退出。若退出未获确认，页面会提示。签名通知按平台 sessionId 使所有关联会话失效，重复、未知会话和有效探活返回 200，验签失败返回 403。

## 环境联调

先在测试平台执行连接检查（有效和错误签名分别应为 200、403）。用普通账号从工单深链接登录，确认回到原页面并检查初始权限。分别验证令牌轮换、后台空闲超时、用户主动退出、管理员强制下线，以及主备切换后重新登录。仅完成平台连接检查不能证明实际业务退出生效。
