# oauth-provider Specification

## Purpose

定义本服务作为 OAuth 2.0 Provider 对外暴露时，授权码流程（含浏览器重定向与同意授予）、PKCE、refresh token 与 userinfo 端点，以及 opaque access token 在 AuthChecker 中的 scope 解析与鉴权语义。

## ADDED Requirements

### Requirement: 授权码流程必须以服务端重定向闭环

第三方客户端访问 /oauth/authorize 时，若资源拥有者未登录，系统 MUST 引导其登录；
已登录时 MUST 校验 client_id、redirect_uri（必须命中该 client 登记的 redirect_uris）与 scope。
对未记忆授权的用户，系统 MUST 展示同意页或等价确认流程；用户确认后 MUST 以 302 将浏览器重定向回
redirect_uri?code=...&state=...，不得再返回 JSON 授权码。

授权码与 state MUST 在服务端绑定存储，重定向回跳时 state MUST 与原请求一致，否则拒绝兑换。

#### Scenario: 已登录用户走完授权码流程

- WHEN 已登录用户访问 /oauth/authorize?client_id=...&redirect_uri=...&state=abc&response_type=code
- AND 该 client 已登记该 redirect_uri
- THEN 系统 MUST 在用户确认后将该浏览器 302 重定向到 redirect_uri?code=...&state=abc
- AND MUST NOT 以 JSON 形式直接返回授权码

#### Scenario: 未登录用户被要求先登录

- WHEN 未登录用户访问 /oauth/authorize?...
- THEN 系统 MUST 引导其登录
- AND 登录完成 MUST 回到同一 authorize 请求继续流程

#### Scenario: redirect_uri 未登记则拒绝

- WHEN 客户端请求未登记在其 redirect_uris 中的 redirect_uri
- THEN 系统 MUST 拒绝该授权请求
- AND MUST NOT 向该 URI 重定向

#### Scenario: state 不匹配则拒绝兑换

- WHEN 兑换授权码时携带的 state 与服务端存根不一致
- THEN 系统 MUST 拒绝 token 兑换

### Requirement: 授权授予必须可记忆与撤销

系统 MUST 持久化用户对某 client 的授权授予（OAuthGrant：user_id, client_id, scope）。
对同一 user+client 已存在授权记录时，authorize 流程 MUST 跳过同意页直接发码。
系统 MUST 提供列出该用户全部授权与按 client 撤销授予的能力；撤销后下一次 authorize MUST 再次展示同意页。

#### Scenario: 已授权则跳过同意页

- WHEN 用户对某 client 已存在授权记录且 scope 未收缩
- THEN 再次访问 /oauth/authorize 时 MUST 不展示同意页
- AND MUST 直接发码

#### Scenario: 撤销后重新确认

- WHEN 用户撤销对某 client 的授权
- THEN 下一次 authorize 流程 MUST 重新展示同意页

### Requirement: 授权码流程必须支持 PKCE

系统 MUST 支持在 /oauth/authorize 传入 code_challenge 与 code_challenge_method（S256 优先，plain 仅作 fallback）。
颁发授权码时若带了 code_challenge，兑换端 MUST 在 /oauth/token 提供 code_verifier，且系统 MUST 校验
verifier 经 method 派生后与 challenge 一致；未带 verifier 或校验失败 MUST 拒绝兑换。
不带 challenge 的既有授权码路径 MUST 不受影响。

#### Scenario: 带 challenge 的授权码必须校验 verifier

- WHEN 授权码在颁发时绑定了 code_challenge=S256(verifier)
- AND 兑换时未提供 code_verifier
- THEN 系统 MUST 拒绝兑换

#### Scenario: 无 challenge 的旧路径仍可用

- WHEN 授权码未绑定 code_challenge
- THEN 兑换时 MUST 不要求 code_verifier
- AND 流程 MUST 与现状一致

### Requirement: 必须签发与支持 refresh token

系统 MUST 在 authorization_code 兑换成功时一并签发 refresh_token（opaque，独立哈希列存储）。
系统 MUST 支持 refresh_token grant：以有效且未撤销的 refresh_token 换取新的 access_token（可选择性轮转 refresh_token）。
系统 MUST 支持撤销 refresh_token（复用 /oauth/revoke，按 token 类型识别）。
client_credentials 授予（无用户）MUST NOT 签发 refresh_token。

#### Scenario: 授权码兑换同时返回 refresh_token

- WHEN 一次 authorization_code 兑换成功
- THEN 响应 MUST 包含 refresh_token
- AND 该 refresh_token MUST 可单独用于刷新

#### Scenario: refresh_token 被吊销后不可再用

- WHEN 某 refresh_token 已被 /oauth/revoke 吊销
- THEN 使用该 refresh_token 兑换 MUST 被拒绝

#### Scenario: 机器凭证不签发 refresh_token

- WHEN 使用 client_credentials grant 换取 token
- THEN 响应 MUST NOT 包含 refresh_token

### Requirement: 必须提供 OAuth userinfo 端点并受 scope 约束

系统 MUST 提供 GET|POST /oauth/userinfo 端点，接受 Bearer access_token，返回资源拥有者声明
（至少 sub、name、preferred_username、email、email_verified）。
返回的 claim 集合 MUST 受该 access_token 的 scope 收敛：未携带 email scope 时 MUST NOT 返回 email 相关声明。
该端点的声明构造逻辑 MUST 与 OIDC /sso/userinfo 共享同一公共 helper。

#### Scenario: 有效 token 读取本人声明

- WHEN 客户端以有效 Bearer access_token 调用 /oauth/userinfo
- THEN 响应 MUST 包含该 token 持有用户的 sub 与 name

#### Scenario: 缺 email scope 不泄露 email

- WHEN 该 access_token 的 scope 不含 email
- THEN /oauth/userinfo 响应 MUST NOT 包含 email 或 email_verified

### Requirement: userinfo 声明构造逻辑必须可复用

系统 MUST 提供公共函数，根据 user 实体与 scope 构造 userinfo 声明结构，供 /oauth/userinfo 与 /sso/userinfo 共用。
scope 到 claim 的映射 MUST 在两处一致。

#### Scenario: 两端点共享声明映射

- WHEN 同一用户、同一 scope 分别调用 /oauth/userinfo 与 /sso/userinfo
- THEN 两者返回的用户声明字段 MUST 一致
