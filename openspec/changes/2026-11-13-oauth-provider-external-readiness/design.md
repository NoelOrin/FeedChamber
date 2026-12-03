# 设计：OAuth 2.0 Provider 对外可用最小集

## Context

本服务已在 internal/gateway/oauth_provider.go 实现 OAuth 2.0 Provider 雏形：client 注册/管理（admin）、
/oauth/authorize（现仅返回 JSON 授权码，不做浏览器重定向与同意页）、/oauth/token（authorization_code + client_credentials）、
/oauth/revoke（RFC 7009）。gateway/auth.go 的 AuthChecker 已把 opaque access token 落到 oauth_tokens 表并接入
internal/authz 的 scope 到权限码判定，因此 token 已经能调业务接口。缺口在授权码流程的「浏览器侧闭环 + 同意」、
PKCE、refresh token、以及 OAuth 2.0 自身的 userinfo 端点。OIDC SSO（sso_oidc.go）已有 userinfo 与 id_token，
但 SSO 的 authorize 不校验 redirect_uri 且为单租户，其加固不在本次范围。详见 proposal.md 的 Why。

## Goals / Non-Goals

Goals:
- 让第三方应用能完整走完授权码流程（登录 → 同意 → 302 回跳）。
- 让公开客户端（SPA / 移动端）可用 PKCE 安全接入。
- 让第三方无需每 24h 重走流程，可凭 refresh token 续期。
- 让持有 access_token 的客户端能读取资源拥有者资料（受 scope 约束）。

Non-Goals:
- OIDC SSO 的 redirect_uri 校验 / 多租户化 / 设置 UI / 密钥轮换（后续提案）。
- RFC 7662 token introspection（本次只补 userinfo，网关内部校验足够）。
- 同意授予的前端页面（后端先就绪，前端可后续接入）。
- client_credentials 的 refresh / consent。

## Decisions

### D1. 授权端点复用现有 cookie 登录态，重定向走既有 OAuth 裸响应例外
/oauth/authorize 当前挂 protected（需 Bearer 或 session），可直接复用 master_session cookie 判定登录态
（与 consumer OAuth callback 同源）。重定向用 ctx.Redirect(... 302)，这是既有 OAuth/协议端点允许的裸响应例外
（统一响应信封的例外清单已含 OAuth 协议端点）。redirect_uri 校验复用现有 clientAllowsRedirect(client.RedirectURIs, uri)。

### D2. 授权授予新增 OAuthGrant 模型，按 user+client 记忆
新增 oauth_grants 表 (user_id, client_id, scope, created_at)。authorize 流程在已登录后查该表：命中且 scope 未收缩则跳过同意页。
同意页由前端 GET 页面承载（路由已存在 app/web/app/(auth)/oauth/page.tsx 用于 consumer），本变更为其扩展 provider 同意分支，
或后端在 GET 时若缺授权则渲染轻量 HTML 同意页（二选一，倾向前端页面以复用 shadcn）。撤销端点 POST /oauth/grants/{clientId}/revoke
与列表 POST /oauth/grants/list（protected，仅本人）。

### D3. state 绑定存根
授权码（OAuthAuthorize 表）已有 Code+UserID+Scope+RedirectURI+ExpiresAt，新增 state 字段（或编码进 code 存储）。
兑换时比对客户端回传的 state 与服务端存根；不匹配按 invalid_grant 拒绝。

### D4. PKCE 落库到 OAuthAuthorize 与 OAuthToken
OAuthAuthorize 扩 code_challenge / code_challenge_method；颁发授权码时若带了 challenge 则在 token 兑换时强制 code_verifier。
OAuthToken 不直接存 challenge（授权码已校验），但 refresh token 路径无 challenge 概念，故 PKCE 仅作用于 authorization_code 兑换。

### D5. refresh token 单独哈希列
OAuthToken 新增 refresh_token 哈希列（refresh_token_hash）与 access_token 同表，refresh_token 为 opaque（of_rt_ 前缀 + 32B）。
authorization_code 兑换时一并签名并落库；refresh_token grant 校验 revoked 与过期，签发新 access_token，并可选轮转 refresh_token
（旧 refresh 置 revoked）。client_credentials 路径不签发 refresh（无 user，无意义）。

### D6. userinfo 声明抽公共 helper
在 internal/gateway 新增 userinfoClaims(user *model.User, scope string) map[string]any，按 scope 收敛
（email scope 才返回 email/email_verified）。/oauth/userinfo 与 /sso/userinfo 共用，消除两处声明不一致
（现状 sso Discovery 声明 email 但 /sso/userinfo 不返回）。/oauth/userinfo 挂 routes_public（Bearer 鉴权由 AuthChecker 处理），
GET 与 POST 双暴露（只读查询允许 GET，但必须与后端方法一致——选 POST 为主、GET 兼容浏览器/oidc 习惯）。

## Risks / Trade-offs

- [R1 open-redirect] 重定向必须先校验 redirect_uri 命中 client 登记值（clientAllowsRedirect 已存在），否则引入开放重定向。
  → 缓解：authorize 第一步即校验 redirect_uri，未登记直接 rejected，绝不向未登记 URI 跳转。
- [R2 PKCE 与旧路径] 带 challenge 的授权码强制 verifier，可能让现存「后端代发授权码」调用需同步传入 verifier。
  → 缓解：challenge 全可选；不带则维持现状，不破坏旧集成。
- [R3 refresh token 长期有效] 默认 TTL 需与 access_token 解耦并设上限；封号/改密/登出须同步吊销相关 refresh。
  → 缓解：refresh 兑换走 lookupOAuthAccessToken 的 revoked 校验；封号/改密触发时一并按 user_id 吊销该用户所有 refresh
    （在 ban / UpdateRole / logout-all 路径增加按 user_id 清理 oauth_tokens）。
- [R4 userinfo 越权泄露] 声明必须按 scope 收敛，避免未授权 email 泄露。 → 缓解：D6 的 scope 收窄 + 单测断言。

## Migration Plan

- AutoMigrate 新增 oauth_grants 表、OAuthAuthorize.state、OAuthToken.refresh_token_hash（均向后兼容，旧 token 列为空仍可兑换）。
- 部署即生效，无存量数据迁移；旧 access token 无 refresh 属预期。
- 回滚：若变更异常，可回退二进制（新列/表留空不影响旧流程）；不强制清理新增列。

## Open Questions

- 同意页由前端页面承载还是后端渲染轻量 HTML？倾向前端页面（复用 app/web/app/(auth)/oauth/page.tsx 的 provider 分支），待前端排期。
- refresh token 默认 TTL 与是否每刷轮转 refresh 的具体数值，待实现时按 settings 配置（新增 oauth_refresh_token_ttl）。
