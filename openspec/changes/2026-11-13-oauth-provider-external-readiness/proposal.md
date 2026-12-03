# OAuth 2.0 Provider 对外可用最小集

提案状态：草案（待评审） · 创建日期：2026-11-13

## Why

internal/gateway/oauth_provider.go 已经把本服务作为 OAuth 2.0 Provider：client 注册/管理（admin）、
/oauth/authorize（GET+POST）、/oauth/token（authorization_code + client_credentials）、
/oauth/revoke（RFC 7009）都已实现，且 gateway/auth.go 的 AuthChecker 已把 opaque access token
落到 oauth_tokens 表并接入 internal/authz 的 scope 到 权限码判定。token 签发与 API 校验这条主干已打通。

但第三方应用实际无法走完授权码流程：

1. /oauth/authorize 直接 pkg.Success 返回 {code, state} 的 JSON，既不把浏览器 302 跳回
   redirect_uri?code=…&state=…，也没有任何同意页（user consent）。资源拥有者在浏览器里拿不到一次服务端重定向。
2. 没有 PKCE（code_challenge / code_verifier 全仓为零）。公开客户端（SPA / 移动端）无法安全保管
   client_secret，RFC 8252 要求 PKCE。
3. 没有 refresh token，access_token 默认 24h（见 pkg.OAuthAccessTokenTTL），到期后第三方必须重走完整
   authorize 流程，静默集成会断。
4. OAuth 2.0 Provider 没有 userinfo 端点（OIDC 侧有 /sso/userinfo），持有 access_token 的客户端读不到
   资源拥有者资料（sub / name / email）。

> OIDC SSO IdP（internal/gateway/sso_oidc.go）已能发 id_token + userinfo，但 SSOProvider.Authorize
> 不校验 redirect_uri（open-redirect 风险）且为单租户。其加固（redirect_uri 校验、多租户复用
> OAuthClient 注册表、SSO 设置 UI / 密钥轮换）不在本次范围，列为后续提案。

## What Changes

### 授权端点（授权码流程闭环）

- /oauth/authorize（GET）：未登录 到 引导登录；已登录 到 校验 client / redirect_uri / scope；
  无记忆授权则渲染/跳转同意页；用户确认后 302 跳回 redirect_uri?code=…&state=…。
- 新增 同意授予 持久化：OAuthGrant 模型（user_id, client_id, scope），已授权则跳过同意页；
  提供 我的授权 列表与撤销（但不强制本次一并做前端，后端先就绪）。
- state 由客户端传入并原样回显；后端校验 code 与 state 绑定（重定向回跳时 state 必须匹配存根）。

### PKCE

- /oauth/authorize 接受可选 code_challenge + code_challenge_method（S256，plain 仅 fallback）。
- /oauth/token 的 authorization_code 流程接受 code_verifier 并在兑换前校验；
  颁发 code 时若带 challenge 则兑换端 MUST 提供 verifier，否则拒绝。

### Refresh Token

- /oauth/token 新增 refresh_token grant；authorization_code 兑换时一并签发
  refresh_token（opaque，落 oauth_tokens，refresh_token 单独哈希列）。
- 提供 refresh token 的吊销（复用 /oauth/revoke，按 token 类型识别）。

### UserInfo（OAuth 2.0 Provider）

- 新增 GET|POST /oauth/userinfo：以 Bearer access_token 读取资源拥有者声明
  （sub / name / preferred_username / email / email_verified），按 token 的 scope 收窄 claim。
  与 OIDC 侧 /sso/userinfo 共享声明构造逻辑（抽公共 helper）。

### 协议形状合规

- /oauth/authorize 的浏览器跳转与 302 属协议语义，沿用既有 OAuth 例外（裸 ctx.Redirect 允许）；
  well-known / token / revoke / userinfo 继续按 RFC 形状输出（非统一信封），与现有 Provider 端点一致。
- make swag 补全：/oauth/userinfo 加入 openapi.json（well-known 端点不进 swag，维持现状）。

## Capabilities

### New Capabilities
- oauth-provider: 本服务作为 OAuth 2.0 Provider 对外暴露时的契约——授权码流程（浏览器重定向 + 同意授予）、PKCE、refresh token、userinfo，以及 token 在 AuthChecker 中的 scope 解析与鉴权语义。

### Modified Capabilities
（本次不修改既有 specs 的 requirement；api-style 的 协议端点 MUST GET 已被现有 OAuth 端点满足，本变更沿用。）

## Non-goals

- OIDC SSO 加固：redirect_uri 校验、多租户化、SSO 设置 UI 与密钥轮换——列为后续提案。
- Token introspection（RFC 7662）：本次不引入 /oauth/introspect；网关内部 lookupOAuthAccessToken 已够用，外部资源服务器校验留待专用提案。
- client_credentials 的 refresh/consent：机器凭证无用户、无同意页，本次不为它发 refresh token。
- 授权授予的前端页面：后端先就绪，我的授权列表 / 撤销 前端可后续接入。

## 影响面

| 区域 | 变更 |
|---|---|
| app/server/internal/model/ | 新增 OAuthGrant；OAuthToken 扩 RefreshTokenHash / CodeChallenge / CodeChallengeMethod |
| app/server/internal/gateway/oauth_provider.go | 重写 Authorize（重定向 + 同意 + state 绑定）、Token（PKCE 校验 + refresh_token grant）、新增 Userinfo；抽 userinfo 声明 helper |
| app/server/internal/gateway/token.go | 扩 storeOAuthAccessToken 写 refresh/challenge；新增 refresh token 校验 |
| app/server/internal/router/routes_public.go / routes_session.go | 注册 /oauth/userinfo；/oauth/authorize 重定向不需权限但需登录态 |
| app/server/server/iris.go | AutoMigrate 登记新列/表 |
| app/server/internal/gateway/oauth_provider_test.go | 补 PKCE / refresh / userinfo / 同意流程用例 |
| docs/docs.go / openapi.json | make swag 补 /oauth/userinfo |

## 风险

1. 同意页与重定向引入 CSRF/开放重定向面：授权码流程必须先校验 redirect_uri 命中 client 登记的
   redirect_uris（现有 clientAllowsRedirect 可复用），并校验 state 绑定，否则会引入 open-redirect。
2. PKCE 与现存公开客户端耦合：新授权码若带 code_challenge，兑换端必须提供 code_verifier，
   现存不带 challenge 的服务器端授权路径不受影响（challenge 可选）。
3. refresh token 长期有效：refresh token 默认 TTL 应与 access token 解耦并设上限；
   撤销沿用 revoked 列，登出/封号/改密需同步吊销相关 refresh token（与现有 session 吊销一致）。
4. userinfo 声明收敛：userinfo 必须按 scope 收窄（如不含 email scope 则不返回 email），避免越权泄露。
