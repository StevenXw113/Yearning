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

三个地址都要按原文登记，保留显式端口（包括 `:443`），不要添加末尾斜杠、查询串或 `#`。在 SSO 为测试用户授权访问该应用，不需要给登录角色绑定业务资源。不要把旧 SDK 的 JSON 通知地址用于 OIDC。Echo Web 已转发 `/sso/` 并保留实际 Host。避免记录回调查询、请求表单和令牌；不要把回环开发实例暴露到公网。公司平台用于关联后台注销时需要在 ID Token 提供 `sid`；缺省时仍可本地登出及通过 UserInfo 核验，但后台通知无法按 `sid` 注销该会话。上线验收应核验此字段和实际后台通知。

## 在平台设置中管理（保留常驻管理员）

1. 确认可通过常驻管理员登录，关闭旧 SSO 和 `[OIDC].Enable`，不设置 `OIDC_ENABLE` 或将其留空。没有已保存的配置时，默认不开启 OIDC。
2. 在 API 服务环境注入 `OIDC_ISSUER` 和 `OIDC_CLIENT_SECRET`，重启服务。前者必须与企业平台提供的 HTTPS Issuer 完全一致，不带末尾斜杠、发现文档路径或 `/api/sso/v1`；后者不会存入数据库或返回浏览器。
3. 系统管理员进入 **平台设置 → OIDC Provider**。填写登录按钮名称、Issuer、Client ID、HTTPS 回调地址、认证方式和范围。配置了 `LocalAdmin.Origin` 时，回调须为该地址加 `/sso/callback`。将页面显示的三个地址登记到企业平台。尚未注入密钥时可以保存停用配置。
4. 打开启用开关并保存，重启 API 服务后核对「当前已启用」并验证登录。修改已启用的配置或停用登录也需要重启。启动时校验失败将保留常驻管理员入口，检查 API 日志和环境变量后再重启。

明确设置 `OIDC_ENABLE=true` 或 `false`、配置文件已启用 OIDC、旧 SSO 正在使用或未保留常驻管理员时，页面只读。部署配置优先，平台保存的记录不会被覆盖；解除部署接管前应确认之前的记录是否仍适用。平台管理模式不从页面设置初始管理员，使用「成员与授权」分配角色。

## 由部署配置管理

```toml
[OIDC]
Enable = true
AutoLogin = false
Issuer = "https://<SSO 应用详情中的实际 Issuer>"
ClientID = "<应用获批的 Client ID，不是应用编码>"
RedirectURI = "https://yearning.example.com/sso/callback"
AuthMethod = "client_secret_basic"
Scopes = "openid profile email"
```

通过主进程环境注入 `OIDC_CLIENT_SECRET`。**不要将密钥写入 TOML、Git、聊天或命令行参数。** 部署管理模式下，可用 `OIDC_ENABLE`、`OIDC_AUTO_LOGIN`、`OIDC_ISSUER`、`OIDC_CLIENT_ID`、`OIDC_REDIRECT_URI`、`OIDC_AUTH_METHOD`、`OIDC_SCOPES`、`OIDC_DISPLAY_NAME` 覆盖配置。关闭 `SSO_ENABLE` 和 `[SSO].Enable`。如果未保留常驻管理员，首次启用前需要指定 `AdminSubjects`（字符串数组）或 `OIDC_ADMIN_SUBJECTS`（逗号分隔的字符串 `sub`）；已有常驻管理员时建议留空，企业成员登录后再显式授权。首次登录的指定主体才会初始化管理员角色，不读取 IdP 角色做业务授权。

按 `(iss, sub)` 绑定企业成员，`sub` 始终按字符串保存。从 UserInfo 更新姓名、登录名和已验证邮箱。仅 `email_verified` 为布尔值 `true` 时保留邮箱；无邮箱或未验证仍可登录。相同姓名、登录名或邮箱不自动合并。旧 SDK 成员不会自动继承到 OIDC 成员，切换前应盘点旧工单和授权，按已核验身份人工重新授权。本地 `local_admin` 保持不变。

## 自动登录与手动入口

自动跳转默认关闭。首次接入先手动验证登录、统一退出和常驻管理员入口，再按管理方式开启：平台管理在 **平台设置 → OIDC Provider → 自动跳转企业登录** 打开并保存；部署管理设置 `AutoLogin = true` 或 `OIDC_AUTO_LOGIN=true`。重启 API 服务后生效。

- 打开首页 `/front/` 或受保护的业务链接时，未登录用户自动进入公司登录页。已有同一 IdP 浏览器会话且获准访问时，无需再点企业登录按钮；登录成功后返回原站内页面。不要设置 `prompt`、`max_age` 或 `offline_access`。
- 将 `https://yearning.example.com/#/login` 加入书签。此入口始终手动登录，允许的来源可选择「本地管理员登录」。也可使用 `/#/login?auto_sign_in=false`。这些是浏览器页面，**不能**登记为回调地址。
- 授权失败、回调过期、会话失效或退出后均停留在手动登录页，避免重复发起授权。常驻管理员只退出本地会话。关闭自动跳转不影响 OIDC 手动登录。

## 验收

1. 在同一浏览器先登录使用相同 Issuer 的另一应用，再打开 Yearning 业务链接。验证自动登录、原页面回跳和重复登录关联同一成员；无应用权限账号不能登录。普通企业成员默认仅有测试角色。另用无痕窗口检查管理员手动入口。
2. 检查 Echo Web 是否转发 `/sso/`、`/api/` 及 WebSocket；避免输出授权码、令牌和密钥。Yearning 通过发现文档获取同一 Issuer 源下的端点和 JWKS，验证 `iss`、`aud`、时间与登录 nonce，并比对 UserInfo 的 `sub`。
3. 本地会话最长 8 小时、空闲上限 30 分钟；企业平台可提前终止授权。后台轮询不续期，访问令牌到期后被动请求返回 `401 activity_required`，下一次用户操作才尝试单次轮换，不重放原请求。刷新失败需重新登录。生产任务仍按平台成员状态和角色复核，不靠后台刷新登录会话维持资格。
4. 从 Yearning 退出，先撤销本地会话，再通过浏览器表单 POST 到发现的 `end_session_endpoint`，回跳时验证一次性 `state`。缺少 ID Token 时仍提交 `client_id`、退出回跳地址与 `state`，如有确认页面须完成确认；关闭该页不能证明 SSO 已退出。从 SSO 退出时，检查后台签名通知只注销对应 `sid`，不影响另一浏览器及 `local_admin`。

5. 用另一浏览器同时登录，确认一个浏览器退出不会注销另一浏览器。后台通知是尽力发送的，应通过新的受保护请求确认状态，不以原标签页仍有内容判断。仅记录路径、时间和状态码。
