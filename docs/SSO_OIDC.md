# 企业 SSO（OIDC）登录

Yearning 使用 OpenID Connect Authorization Code Flow，通过企业认证平台登录。配置一个固定 issuer，支持发现文档、ID Token 签名/issuer/audience/有效期校验、nonce、PKCE S256 和 UserInfo subject 校验。登录 state 与浏览器 HttpOnly Cookie 绑定，有效期 5 分钟且只能使用一次。

## 配置 Yearning

在 `conf.toml` 设置以下配置，重启后登录页出现“企业 SSO 登录”按钮：

```toml
[Oidc]
Enable = true
Issuer = "https://sso.example.com/realms/company"
ClientId = "yearning"
ClientSecret = "" # 使用 OIDC_CLIENT_SECRET 环境变量注入真实密钥
RedirectUrL = "https://sql.example.com/oidc/_token-login"
Scope = "openid profile email"
DisplayName = "" # 可改为公司登录入口名称
DisableAutoCreate = false
UserNameKey = "preferred_username"
RealNameKey = "name"
EmailKey = "email"
```

`Issuer` 是企业平台提供的完整 issuer，必须与发现文档和 ID Token 的 `iss` 一致。后端通过 `<Issuer>/.well-known/openid-configuration` 获取授权、Token、UserInfo 和 JWKS 地址，首次点击登录时加载发现文档；签名公钥支持轮换。通常无需设置 `AuthUrl`、`TokenUrl`、`UserUrl`，已有配置中的这些字段可用于覆盖发现结果。

生产环境的 issuer、回调和显式覆盖的端点需要 HTTPS；HTTP 仅允许 localhost 和回环 IP，供本地开发。使用 Vite 开发服务时，将回调配置为 `http://127.0.0.1:5173/oidc/_token-login` 并始终从该地址登录，开发代理已转发整个 `/oidc` 路径。内网自签名证书应加入应用容器/主机的系统信任库。

前端、API 和 `/oidc/*` 必须通过同一个公开域名访问，反向代理应保留 Cookie。回调使用 GET/query，不能配置为 `form_post`。即使 HTTPS 在代理终止，也须将 `RedirectUrL` 配成浏览器实际访问的 HTTPS 地址，应用据此设置 Secure Cookie。

## 环境变量与容器

环境变量优先于 TOML，设置空字符串会清空对应字段：

| 环境变量 | TOML 字段 | 默认值 |
| --- | --- | --- |
| `OIDC_ENABLE` | `Enable` | `false` |
| `OIDC_ISSUER` | `Issuer` | 无，启用时必填 |
| `OIDC_CLIENT_ID` | `ClientId` | 无，启用时必填 |
| `OIDC_CLIENT_SECRET` | `ClientSecret` | 无，启用时必填 |
| `OIDC_REDIRECT_URL` | `RedirectUrL` | 无，启用时必填 |
| `OIDC_SCOPE` | `Scope` | `openid profile email` |
| `OIDC_DISPLAY_NAME` | `DisplayName` | 空，使用登录页的中英文文案 |
| `OIDC_DISABLE_AUTO_CREATE` | `DisableAutoCreate` | `false` |
| `OIDC_USERNAME_KEY` | `UserNameKey` | `preferred_username` |
| `OIDC_REALNAME_KEY` | `RealNameKey` | `name` |
| `OIDC_EMAIL_KEY` | `EmailKey` | `email` |
| `OIDC_AUTH_URL` | `AuthUrl` | 发现文档的授权端点 |
| `OIDC_TOKEN_URL` | `TokenUrl` | 发现文档的令牌端点 |
| `OIDC_USER_URL` | `UserUrl` | 发现文档的 UserInfo 端点 |

布尔值支持 `true` / `false`。应用总会请求 `openid` scope。未设置用户名/姓名/邮箱映射和 scope 时使用上表默认值。

在 `docker/docker-compose.yml` 的 `yearning.environment` 添加，或通过 Compose override 合并以下内容：

```yaml
services:
  yearning:
    environment:
      OIDC_ENABLE: "true"
      OIDC_ISSUER: "https://sso.example.com/realms/company"
      OIDC_CLIENT_ID: "yearning"
      OIDC_CLIENT_SECRET: "${OIDC_CLIENT_SECRET:?请设置企业认证客户端密钥}"
      OIDC_REDIRECT_URL: "https://sql.example.com/oidc/_token-login"
```

仅在宿主机 `.env` 中写变量不会自动传入容器，需要在 Compose 的 `environment` 中声明。Kubernetes 使用相同变量，通过 Secret 注入 `OIDC_CLIENT_SECRET`。允许应用访问发现文档、Token、UserInfo 和 JWKS 端点，浏览器需要能访问授权端点。

## Keycloak

1. 在目标 realm 创建 OpenID Connect 客户端，Client ID 为 `yearning`。
2. 开启 Client authentication 和 Standard flow，使用客户端密钥认证，并开启/要求 PKCE S256。
3. 将 Valid redirect URIs 精确设为 `https://sql.example.com/oidc/_token-login`，不要使用通配符。
4. `Issuer` 填 realm URL，例如 `https://sso.example.com/realms/company`。如果实际部署带 `/auth` 前缀，issuer 也要带上。
5. 确保 `profile` / `email` scopes 能提供 `preferred_username`、`name`、`email`。在企业平台配置用户、组织访问策略与 MFA。

## Microsoft Entra ID

1. 在目标租户创建应用注册，选择组织要求的账号范围，使用该租户的固定 issuer。
2. 添加 Web 平台，回调精确设为 `https://sql.example.com/oidc/_token-login`。
3. `ClientId` 使用 Application (client) ID；`ClientSecret` 使用新建客户端密钥的 **Value**。
4. `Issuer` 设为 `https://login.microsoftonline.com/<tenant-id>/v2.0`，将 `<tenant-id>` 替换为实际租户 ID。不要使用 `common` / `organizations` 代替固定租户。
5. 申请 `openid profile email` scopes。用户名默认读取 ID Token 的 `preferred_username`；UserInfo 不包含该字段时保留 ID Token 中的值。`name` 和 `email` 为可选资料，缺失时允许为空。
6. 在企业应用中配置“需要分配”及用户/组分配，按组织要求启用条件访问和 MFA。

## 账号、权限和升级

账号与 `SHA-256(issuer + NUL + subject)` 绑定，存入 `core_accounts.oidc_identity`，并有唯一索引。启动升级会自动添加可空字段和索引，本地账号保持 NULL。身份相同、用户名后来变更时仍登录原账号，保留 Yearning 中的用户名、资料和权限。

默认首次登录自动创建账号和空权限组成员记录，初始没有数据源权限、不是审计员；管理员随后在 Yearning 分配权限。用户名、姓名、邮箱沿用现有表结构，分别最多 50 个字符；用户名必填，可配置为 `sub` 等短且稳定的字符串 claim。新账号不会自动获得 `admin` 或 `[General].SuperUsers` 中预留的身份。

同名本地账号或旧版按用户名登录的 OIDC 账号不会自动绑定。企业身份需要继承已有账号时，由管理员先从认证平台核实准确的 issuer 和 subject，再在元数据库中明确绑定，例如：

```sql
-- 先确认目标账号、认证平台和 subject 属于同一个人。
SELECT id, username, oidc_identity FROM core_accounts WHERE username = 'alice';

UPDATE core_accounts
SET oidc_identity = SHA2(CONCAT('https://sso.example.com/realms/company', CHAR(0), '实际的-sub'), 256)
WHERE username = 'alice' AND oidc_identity IS NULL;
```

确认更新影响一行后再登录。不要根据邮箱或用户名猜测 subject，也不要批量自动绑定。首次接入前可为既有员工账号预先完成绑定，再启用 `DisableAutoCreate = true` 限制仅已绑定账号可登录。本地密码登录继续可用；SSO 的 MFA 由企业认证平台负责。

旧配置升级时需要补充 `Issuer`；只有授权/Token/UserInfo URL 已不足以启用登录。前后端应同步升级，新前端使用一次性 Cookie 会话领取 JWT，忽略旧的 URL token 参数。

## 登录流程与排查

1. 前端读取 `GET /oidc/state`，显示企业入口；每次点击 `GET /oidc/_token-login` 才新建授权流程，避免登录页打开太久导致 state 提前失效。
2. 企业平台验证用户后 GET 回调 `/oidc/_token-login?code=…&state=…`，后端校验浏览器 Cookie、一次性 state、PKCE、ID Token 和 UserInfo。
3. 成功后重定向 `/#/login?oidcLogin=1`，浏览器携带一分钟有效的 HttpOnly Cookie，前端 POST `/oidc/session` 领取 JWT。URL 中没有 JWT、用户资料或企业令牌。
4. 失败或取消后回到登录页显示错误，用户可重新发起认证；用户资料、企业 access token、refresh token 不写入 URL 和日志。

出现会话过期时检查浏览器 Cookie、公开域名、HTTPS 和回调地址是否一致，确认回调为 GET。认证服务不可用时检查 issuer、发现文档连通性和证书信任；登录失败时检查客户端密钥、回调白名单、用户分配、用户名字段长度、同名账号冲突及已有账号绑定。

登录事务和一次性会话存于当前进程，服务重启后需要重新登录。部署沿用项目的单实例约束，不支持将一次登录请求分发给多个主应用实例。上线验收需要覆盖真实企业租户认证、数据库升级和反向代理 Cookie 往返。
