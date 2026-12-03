# Tasks — OAuth 2.0 Provider 对外可用最小集

提案：[proposal.md](proposal.md)

> 顺序：1 先打数据模型与共享 helper 地基；2 改 authorize 重定向+同意+state；3 PKCE；4 refresh；5 userinfo；6 路由/seed/swag；7 测试；8 验收。

## 1. 数据模型与共享声明

- [x] 1.1 internal/model/oauth_grant.go：新增 OAuthGrant（ID, UserID, ClientID, Scope, CreatedAt），唯一索引 (user_id, client_id)
- [x] 1.2 internal/model/oauth_authorize.go：扩 State 字段
- [x] 1.3 internal/model/oauth_token.go：扩 RefreshTokenHash 字段
- [x] 1.4 server/iris.go：AutoMigrate 登记 OAuthGrant，新列向后兼容（旧 token 列为空仍可兑换）
- [x] 1.5 internal/gateway/userinfo.go（新）：抽 userinfoClaims(user *model.User, scope string) map[string]any，按 scope 收窄（email scope 才返回 email/email_verified）；供 /oauth/userinfo 与 /sso/userinfo 共用

## 2. 授权端点闭环（重定向 + 同意 + state）

- [x] 2.1 oauth_provider.go 重写 Authorize：未登录引导登录；已登录校验 client/redirect_uri（复用 clientAllowsRedirect）/scope；查 OAuthGrant 决定跳过同意页
- [x] 2.2 授权成功以 302 重定向回 redirect_uri?code=...&state=...（沿用 OAuth 裸响应例外），不再返回 JSON 授权码
- [x] 2.3 授权码存根绑定 state；代币兑换时校验 state 一致，否则 invalid_grant
- [x] 2.4 新增 POST /oauth/grants/list 与 POST /oauth/grants/{clientId}/revoke（protected，仅本人），后端就绪（前端页面后续接入）

## 3. PKCE

- [x] 3.1 Authorize 接受可选 code_challenge + code_challenge_method（S256 优先，plain 仅 fallback），落地到 OAuthAuthorize
- [x] 3.2 /oauth/token 的 authorization_code 流程接受 code_verifier；颁发时若带 challenge，兑换 MUST 校验 verifier 派生一致，否则拒绝
- [x] 3.3 不带 challenge 的既有授权码路径保持不变

## 4. Refresh Token

- [x] 4.1 token.go 扩 storeOAuthAccessToken 一并生成并落库 refresh_token（opaque，独立哈希列）
- [x] 4.2 /oauth/token 新增 refresh_token grant：校验 revoked/过期，签发新 access_token，可选轮转 refresh（旧 refresh 置 revoked）
- [x] 4.3 client_credentials 路径 MUST NOT 签发 refresh_token
- [x] 4.4 /oauth/revoke 兼容按 token 类型识别并吊销 refresh_token

## 5. UserInfo 端点

- [x] 5.1 新增 GET|POST /oauth/userinfo（oauth_provider.go 的 Userinfo）：Bearer access_token 到 userinfoClaims 按 scope 收敛
- [x] 5.2 /sso/userinfo 改为复用同一 userinfoClaims helper，消除声明不一致
- [x] 5.3 补 oauth_refresh_token_ttl 设置 key（默认如 30d），refresh 默认 TTL 与 access_token 解耦

## 6. 路由 / 权限 / 吊销联动 / swag

- [x] 6.1 routes_public.go：注册 /oauth/userinfo（GET+POST）；routes_session.go 注册 /oauth/grants/list 与 /oauth/grants/{clientId}/revoke
- [x] 6.2 封号/改密/登出-all 路径新增：按 user_id 吊销该用户所有 oauth_tokens（含 refresh）
- [x] 6.3 make swag 补全 /oauth/userinfo 注解与 openapi.json（well-known 端点维持不进 swag）

## 7. 测试

- [x] 7.1 oauth_provider_test.go：授权码完整流程（未登录引导登录 / 已登录 302 回跳 / redirect_uri 未登记拒绝 / state 不匹配拒绝）
- [x] 7.2 PKCE：带 challenge 必须 verifier，无 verifier 拒绝；无 challenge 旧路径可用
- [x] 7.3 refresh：授权码兑换返回 refresh；refresh 续期成功；吊销后拒绝；client_credentials 无 refresh
- [x] 7.4 userinfo：有效 token 返回 sub/name；缺 email scope 不返回 email
- [x] 7.5 OAuthGrant：已授权跳过同意页；撤销后重新确认

## 8. 验收

- [x] 8.1 openspec validate --all --strict
- [x] 8.2 cd app/server && go build ./... && go test -race ./...
- [x] 8.3 端到端：注册 client 到 浏览器走 authorize（同意）到 302 回跳 到 用 code 换 token（含 refresh）到 调 /oauth/userinfo 读本人资料 到 用 refresh 续期
- [x] 8.4 bash feedchamber_test.sh -all（关注 oauth/sso 相关用例）