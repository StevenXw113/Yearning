# 企业统一登录：标准 OIDC

Yearning 作为机密客户端接入公司统一平台。OIDC 负责身份和应用准入，业务权限仍由 Yearning「成员与授权」管理。常驻管理员 `local_admin` 不依赖 OIDC。OIDC 和旧 SDK / HTTP 登录可分别配置，但同一 Yearning 实例只能启用一种企业登录协议。OIDC 发现失败不阻止本地管理员登录。

## SSO 后台登记

选择 `OIDC` 接入模式。已有应用按公司指南变更，不重复注册。以下域名仅作占位；必须登记浏览器实际访问的 HTTPS 地址。内网可以使用固定 IP（如 `https://192.168.10.20`），前提是公司 SSO 接受 IP 回调，证书的 IP SAN 匹配且客户端信任签发链。[Echo 内网 IP 部署](DEPLOY_LINUX.md#6-echo-web)。

| 项目 | 地址或选择 |
| --- | --- |
| 回调地址 | `https://yearning.example.com/sso/callback` |
| 退出后回跳 | `https://yearning.example.com/sso/signed-out`（无 `#`，不会自动重新登录） |
| 后台登出 | 选择支持；登记 `https://yearning.example.com/sso/oidc-backchannel-logout` |
| 流程 | Authorization Code、query、PKCE S256；ID Token RS256 |
| 客户端认证 | 优先 `client_secret_basic`；若选 `client_secret_post`，两端一致 |
| 范围 | `openid profile email`；只申请后台允许的范围，`openid` 必需 |

授权测试用户访问该应用。不要把旧 SDK 的 JSON 通知地址用于 OIDC。配置 HTTPS 反向代理、保留实际 Host，避免记录回调查询、请求表单和令牌；不要把回环开发实例暴露到公网。公司平台用于关联后台注销时需要在 ID Token 提供 `sid`；缺省时仍可本地登出及通过 UserInfo 核验，但后台通知无法按 `sid` 注销该会话。上线验收应核验此字段和实际后台通知。

## Yearning 配置

```toml
[OIDC]
Enable = true
Issuer = "https://<SSO 应用详情中的实际 Issuer>"
ClientID = "<应用获批的 Client ID，不是应用编码>"
RedirectURI = "https://yearning.example.com/sso/callback"
AuthMethod = "client_secret_basic"
Scopes = "openid profile email"
```

通过主进程环境注入 `OIDC_CLIENT_SECRET`。**不要将密钥写入 TOML、Git、聊天或命令行参数。** 可用 `OIDC_ENABLE`、`OIDC_ISSUER`、`OIDC_CLIENT_ID`、`OIDC_REDIRECT_URI`、`OIDC_AUTH_METHOD`、`OIDC_SCOPES`、`OIDC_DISPLAY_NAME` 覆盖配置。关闭 `SSO_ENABLE` 和 `[SSO].Enable`。如果未保留常驻管理员，首次启用前需要指定 `AdminSubjects`（字符串数组）或 `OIDC_ADMIN_SUBJECTS`（逗号分隔的字符串 `sub`）；已有常驻管理员时建议留空，企业成员登录后再显式授权。首次登录的指定主体才会初始化管理员角色，不读取 IdP 角色做业务授权。

按 `(iss, sub)` 绑定企业成员，从 UserInfo 更新姓名、登录名和已验证邮箱。相同姓名、登录名或邮箱不自动合并。旧 SDK 成员不会自动继承到 OIDC 成员，切换前应盘点旧工单和授权，按已核验身份人工重新授权。本地 `local_admin` 保持不变。

## 验收

1. 从应用发起登录，允许访问的账号返回工作台，重复登录关联同一成员；无应用权限账号不能登录。验证普通企业成员默认仅有测试角色。
2. 查看代理是否转发 `/sso/`、`/api/` 及 WebSocket；避免输出授权码、令牌和密钥。Yearning 通过发现文档获取同一 Issuer 源下的端点和 JWKS，验证 `iss`、`aud`、时间与登录 nonce，并比对 UserInfo 的 `sub`。
3. 确认过期访问令牌按平台规则一次性轮换。不会发起定时刷新来延续统一会话。应用访问时按 UserInfo 核验准入；生产任务派发前仍逐人核验，不跳过现有审批与人员分离。
4. 从 Yearning 退出，先撤销本地会话，再通过浏览器表单访问发现的结束会话端点，回跳时验证一次性 `state`。从 SSO 退出时，检查后台签名通知只注销对应 `sid`，不影响另一浏览器及 `local_admin`。
