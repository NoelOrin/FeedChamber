package gateway

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"feedchamber/internal/model"
	"feedchamber/internal/pkg"

	"github.com/kataras/iris/v12"
)

// OAuthProvider implements the OAuth 2.0 Authorization Framework (RFC 6749)
// as a provider, supporting authorization_code and client_credentials grant types.
type OAuthProvider struct {
	deps Deps
	db   *gorm.DB
}

// NewOAuthProvider creates a new OAuthProvider with the given dependencies.
func NewOAuthProvider(deps Deps) *OAuthProvider {
	return &OAuthProvider{
		deps: deps,
		db:   deps.DB,
	}
}

// ── Client Registration (admin) ──────────────────────────────────────────────

// 注册 OAuth 客户端
// @Summary      注册 OAuth 客户端
// @Description  把本服务作为 OAuth 2.0 Provider 时，登记一个客户端。
// @Tags         OAuth
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        body body object{name=string,redirect_uris=[]string,scopes=[]string} true "客户端配置"
// @Success      200  {object}  pkg.Response
// @Failure      401  {object}  pkg.Response
// @Router       /oauth/clients [post]
// RegisterClient handles POST /api/v1/oauth/clients.
// Requires admin-level permission (enforced by the route middleware).
func (p *OAuthProvider) RegisterClient(ctx iris.Context) {
	var req struct {
		Name         string `json:"name"`
		RedirectURIs string `json:"redirect_uris"`
		Scopes       string `json:"scopes"`
	}
	if err := ctx.ReadJSON(&req); err != nil {
		pkg.Fail(ctx, pkg.INVALID_PARAMS)
		return
	}
	if req.Name == "" {
		pkg.Fail(ctx, pkg.INVALID_PARAMS, "缺少 name")
		return
	}
	var redirectURIs []string
	if err := json.Unmarshal([]byte(req.RedirectURIs), &redirectURIs); err != nil || len(redirectURIs) == 0 {
		pkg.Fail(ctx, pkg.INVALID_PARAMS, "redirect_uris 必须是非空 JSON 数组")
		return
	}

	clientID := randomString(20)
	// bcrypt rejects inputs longer than 72 bytes; 32 random bytes hex-encode to
	// exactly 64 chars, leaving headroom for the (fixed-length) secret.
	clientSecret := randomString(32)

	hashedSecret, err := bcrypt.GenerateFromPassword([]byte(clientSecret), bcrypt.DefaultCost)
	if err != nil {
		pkg.Fail(ctx, pkg.INTERNAL_ERROR, "客户端密钥哈希失败")
		return
	}

	createdBy := ctx.Values().GetString(pkg.CtxUsername)

	client := &model.OAuthClient{
		ClientID:     clientID,
		ClientSecret: string(hashedSecret),
		Name:         req.Name,
		RedirectURIs: req.RedirectURIs,
		Scopes:       req.Scopes,
		CreatedBy:    createdBy,
		CreatedAt:    time.Now().Unix(),
	}

	if err := p.db.Create(client).Error; err != nil {
		pkg.Fail(ctx, pkg.INTERNAL_ERROR, "客户端创建失败")
		return
	}

	pkg.Success(ctx, map[string]any{
		"client_id":     client.ClientID,
		"client_secret": clientSecret,
		"name":          client.Name,
	})
}

// OAuth 客户端列表
// @Summary      OAuth 客户端列表
// @Description  列出已登记的 OAuth 客户端。
// @Tags         OAuth
// @Produce      json
// @Security     BearerAuth
// @Success      200  {object}  pkg.Response
// @Failure      401  {object}  pkg.Response
// @Router       /oauth/clients/list [post]
// ListClients handles POST /api/v1/oauth/clients/list (admin).
func (p *OAuthProvider) ListClients(ctx iris.Context) {
	var clients []model.OAuthClient
	if err := p.db.Order("created_at DESC").Find(&clients).Error; err != nil {
		pkg.Fail(ctx, pkg.INTERNAL_ERROR, "客户端列表读取失败")
		return
	}
	pkg.Success(ctx, clients)
}

// 更新 OAuth 客户端
// @Summary      更新 OAuth 客户端
// @Description  修改客户端名称、回调地址或权限范围。
// @Tags         OAuth
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id path string true "资源 ID"
// @Param        body body object{name=string,redirect_uris=[]string,scopes=[]string} false "更新字段"
// @Success      200  {object}  pkg.Response
// @Failure      401  {object}  pkg.Response
// @Router       /oauth/clients/{id}/update [post]
// UpdateClient handles POST /api/v1/oauth/clients/{id}/update (admin).
func (p *OAuthProvider) UpdateClient(ctx iris.Context) {
	var id uint
	if _, err := fmt.Sscanf(ctx.Params().Get("id"), "%d", &id); err != nil || id == 0 {
		pkg.Fail(ctx, pkg.INVALID_PARAMS, "client_id 无效")
		return
	}
	var req struct {
		Name         string `json:"name"`
		RedirectURIs string `json:"redirect_uris"`
		Scopes       string `json:"scopes"`
	}
	if err := ctx.ReadJSON(&req); err != nil {
		pkg.Fail(ctx, pkg.INVALID_PARAMS)
		return
	}
	var client model.OAuthClient
	if err := p.db.First(&client, id).Error; err != nil {
		pkg.Fail(ctx, pkg.NOT_FOUND, "客户端不存在")
		return
	}
	if req.Name != "" {
		client.Name = req.Name
	}
	if req.RedirectURIs != "" {
		var uris []string
		if err := json.Unmarshal([]byte(req.RedirectURIs), &uris); err != nil || len(uris) == 0 {
			pkg.Fail(ctx, pkg.INVALID_PARAMS, "redirect_uris 必须是非空 JSON 数组")
			return
		}
		if b, merr := json.Marshal(uris); merr == nil {
			client.RedirectURIs = string(b)
		}
	}
	if req.Scopes != "" {
		client.Scopes = req.Scopes
	}
	if err := p.db.Save(&client).Error; err != nil {
		pkg.Fail(ctx, pkg.INTERNAL_ERROR, "客户端更新失败")
		return
	}
	pkg.Success(ctx, map[string]any{"message": "Client updated"})
}

// 重置 OAuth 客户端密钥
// @Summary      重置 OAuth 客户端密钥
// @Description  轮换客户端的 client_secret。
// @Tags         OAuth
// @Produce      json
// @Security     BearerAuth
// @Param        id path string true "资源 ID"
// @Success      200  {object}  pkg.Response
// @Failure      401  {object}  pkg.Response
// @Router       /oauth/clients/{id}/reset-secret [post]
// ResetClientSecret handles POST /api/v1/oauth/clients/{id}/reset-secret (admin).
func (p *OAuthProvider) ResetClientSecret(ctx iris.Context) {
	var id uint
	if _, err := fmt.Sscanf(ctx.Params().Get("id"), "%d", &id); err != nil || id == 0 {
		pkg.Fail(ctx, pkg.INVALID_PARAMS, "client_id 无效")
		return
	}
	var client model.OAuthClient
	if err := p.db.First(&client, id).Error; err != nil {
		pkg.Fail(ctx, pkg.NOT_FOUND, "客户端不存在")
		return
	}
	secret := randomString(32) // see RegisterClient: bcrypt's 72-byte limit
	hashed, err := bcrypt.GenerateFromPassword([]byte(secret), bcrypt.DefaultCost)
	if err != nil {
		pkg.Fail(ctx, pkg.INTERNAL_ERROR, "客户端密钥哈希失败")
		return
	}
	if err := p.db.Model(&client).Update("client_secret", string(hashed)).Error; err != nil {
		pkg.Fail(ctx, pkg.INTERNAL_ERROR, "客户端密钥重置失败")
		return
	}
	pkg.Success(ctx, map[string]any{"client_id": client.ClientID, "client_secret": secret})
}

// 删除 OAuth 客户端
// @Summary      删除 OAuth 客户端
// @Description  删除客户端并级联撤销其授权。
// @Tags         OAuth
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id path string true "资源 ID"
// @Success      200  {object}  pkg.Response
// @Failure      401  {object}  pkg.Response
// @Router       /oauth/clients/{id}/delete [post]
// DeleteClient handles POST /api/v1/oauth/clients/{id}/delete (admin).
func (p *OAuthProvider) DeleteClient(ctx iris.Context) {
	var id uint
	if _, err := fmt.Sscanf(ctx.Params().Get("id"), "%d", &id); err != nil || id == 0 {
		pkg.Fail(ctx, pkg.INVALID_PARAMS, "client_id 无效")
		return
	}
	if err := p.db.Delete(&model.OAuthClient{}, id).Error; err != nil {
		pkg.Fail(ctx, pkg.INTERNAL_ERROR, "客户端删除失败")
		return
	}
	pkg.Success(ctx, map[string]any{"message": "Client deleted"})
}

// ── Authorization Endpoint ───────────────────────────────────────────────────

// OAuth 授权端点
// @Summary      OAuth 授权端点
// @Description  标准的 OAuth 2.0 授权端点。GET 校验后在已授权时 302 回跳、未授权时渲染同意页；POST 提交同意结果后 302 回跳。
// @Tags         OAuth
// @Produce      html
// @Security     BearerAuth
// @Param        client_id query string true "客户端 ID"
// @Param        redirect_uri query string false "回调地址（须是客户端登记项）"
// @Param        response_type query string true "固定 code"
// @Param        scope query string false "请求的 scope"
// @Param        state query string false "CSRF state，原样回显"
// @Param        code_challenge query string false "PKCE challenge（S256）"
// @Param        code_challenge_method query string false "S256|plain"
// @Success      302 {object} object
// @Failure      401  {object}  pkg.Response
// @Router       /oauth/authorize [get]
// @Router       /oauth/authorize [post]
// Authorize handles GET|POST /api/v1/oauth/authorize.
// Requires the resource owner (user) to be authenticated (session or API key).
// GET: validates the request, then either 302-redirects (when a prior grant
// exists) or renders an HTML consent page (when the user must approve).
// POST: records the grant and 302-redirects back to the client with a code.
func (p *OAuthProvider) Authorize(ctx iris.Context) {
	responseType := ctx.FormValue("response_type")
	if responseType == "" {
		responseType = "code" // default
	}
	if responseType != "code" {
		ctx.StopWithJSON(http.StatusBadRequest, oauthError("unsupported_response_type", "Only response_type=code is supported"))
		return
	}

	clientID := ctx.FormValue("client_id")
	if clientID == "" {
		ctx.StopWithJSON(http.StatusBadRequest, oauthError("invalid_request", "client_id is required"))
		return
	}

	var client model.OAuthClient
	if err := p.db.Where("client_id = ?", clientID).First(&client).Error; err != nil {
		ctx.StopWithJSON(http.StatusBadRequest, oauthError("invalid_client", "Unknown client"))
		return
	}

	redirectURI, rerr := p.resolveRedirectURI(client, ctx.FormValue("redirect_uri"))
	if rerr != "" {
		ctx.StopWithJSON(http.StatusBadRequest, oauthError("invalid_request", rerr))
		return
	}

	// Get the authenticated user from request context (set by gateway middleware)
	userID := ctx.Values().GetString(pkg.CtxUserID)
	if userID == "" {
		// The authorization endpoint is reached by a browser navigation, so an
		// anonymous visitor must be sent to the login page rather than shown a
		// JSON 401. The current URL is carried as ?redirect= so the user lands
		// back here (with the client/state/scope intact) after signing in.
		//
		// Only the path+query is used, never a caller-supplied host: this endpoint
		// is protected by redirect_uri validation and must not become an
		// open-redirector through the login bounce.
		target := ctx.Request().URL.Path
		if q := ctx.Request().URL.RawQuery; q != "" {
			target += "?" + q
		}
		ctx.Redirect("/login?redirect="+url.QueryEscape(target), http.StatusFound)
		return
	}

	requestedScope := ctx.FormValue("scope")
	if verr := p.validateScope(client, requestedScope); verr != "" {
		ctx.StopWithJSON(http.StatusBadRequest, oauthError("invalid_scope", verr))
		return
	}

	// PKCE parameters (optional; public clients SHOULD use them).
	challenge := ctx.FormValue("code_challenge")
	challengeMethod := ctx.FormValue("code_challenge_method")
	if challenge != "" {
		if challengeMethod == "" {
			challengeMethod = "plain"
		}
		if challengeMethod != "S256" && challengeMethod != "plain" {
			ctx.StopWithJSON(http.StatusBadRequest, oauthError("invalid_request", "code_challenge_method must be S256 or plain"))
			return
		}
	}

	state := ctx.FormValue("state")

	// skipConsent is true when an active (user, client) grant already exists.
	skipConsent, err := p.hasActiveGrant(userID, clientID, requestedScope)
	if err != nil {
		ctx.StopWithJSON(http.StatusInternalServerError, oauthError("server_error", "Failed to check authorization grant"))
		return
	}

	// POST = the user submitted the consent form (or an API caller pre-approved).
	if ctx.Method() == http.MethodPost {
		approved := ctx.FormValue("approved") == "true" || ctx.FormValue("approved") == "1"
		if !approved && !skipConsent {
			ctx.StopWithJSON(http.StatusBadRequest, oauthError("access_denied", "Authorization denied"))
			return
		}
		if !skipConsent {
			if err := p.recordGrant(userID, clientID, requestedScope); err != nil {
				ctx.StopWithJSON(http.StatusInternalServerError, oauthError("server_error", "Failed to record authorization grant"))
				return
			}
		}
		p.issueCodeAndRedirect(ctx, &client, userID, requestedScope, redirectURI, state, challenge, challengeMethod)
		return
	}

	// GET
	if skipConsent {
		p.issueCodeAndRedirect(ctx, &client, userID, requestedScope, redirectURI, state, challenge, challengeMethod)
		return
	}
	p.renderConsentPage(ctx, &client, requestedScope, redirectURI, state, challenge, challengeMethod)
}

// resolveRedirectURI picks the effective redirect URI. If the request omits one
// but the client registered exactly one, that one is used; otherwise the
// supplied value must be present in the client's allow-list.
func (p *OAuthProvider) resolveRedirectURI(client model.OAuthClient, supplied string) (string, string) {
	uris := client.RedirectURIList()
	if supplied == "" {
		if len(uris) == 1 {
			return uris[0], ""
		}
		if len(uris) == 0 {
			return "", "client has no registered redirect_uri"
		}
		return "", "redirect_uri is required"
	}
	if !clientAllowsRedirect(client.RedirectURIs, supplied) {
		return "", "redirect_uri is not allowed"
	}
	return supplied, ""
}

// validateScope ensures every requested scope is within the client's allowed set.
// An empty request resolves to the client's full allowed scope, so it always passes.
func (p *OAuthProvider) validateScope(client model.OAuthClient, requested string) string {
	if requested == "" {
		return ""
	}
	allowed := map[string]bool{}
	for _, s := range splitScopes(client.Scopes) {
		allowed[s] = true
	}
	if len(allowed) == 0 {
		return "" // client allows everything it has; empty request is fine
	}
	for _, s := range splitScopes(requested) {
		if !allowed[s] {
			return "Requested scope is not allowed"
		}
	}
	return ""
}

// hasActiveGrant reports whether (user, client) already granted the requested
// scope (or a superset). A narrowed re-request still re-prompts for consent.
func (p *OAuthProvider) hasActiveGrant(userID, clientID, scope string) (bool, error) {
	var grant model.OAuthGrant
	err := p.db.Where("user_id = ? AND client_id = ?", userID, clientID).First(&grant).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return false, err
	}
	// Granted scope must cover the requested scope.
	granted := map[string]bool{}
	for _, s := range splitScopes(grant.Scope) {
		granted[s] = true
	}
	for _, s := range splitScopes(scope) {
		if !granted[s] {
			return false, nil
		}
	}
	return true, nil
}

// recordGrant upserts the (user, client) consent row with the requested scope.
func (p *OAuthProvider) recordGrant(userID, clientID, scope string) error {
	return p.db.Transaction(func(tx *gorm.DB) error {
		var grant model.OAuthGrant
		err := tx.Where("user_id = ? AND client_id = ?", userID, clientID).First(&grant).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return tx.Create(&model.OAuthGrant{
				UserID:   userID,
				ClientID: clientID,
				Scope:    scope,
			}).Error
		}
		if err != nil {
			return err
		}
		// Merge scopes so a later, broader request upgrades the grant.
		merged := mergeScopes(grant.Scope, scope)
		return tx.Model(&grant).Update("scope", merged).Error
	})
}

// issueCodeAndRedirect stores an authorization code and 302-redirects the
// browser back to redirect_uri with code + state (RFC 6749 §4.1.2). This is one
// of the OAuth 2.0 protocol endpoints: its response is a browser redirect, not
// the JSON envelope, so the bare ctx.Redirect is an intentional exception.
func (p *OAuthProvider) issueCodeAndRedirect(ctx iris.Context, client *model.OAuthClient, userID, scope, redirectURI, state, challenge, challengeMethod string) {
	code := randomString(32)
	authCode := &model.OAuthAuthorize{
		Code:                code,
		ClientID:            client.ClientID,
		UserID:              userID,
		Scope:               scope,
		RedirectURI:         redirectURI,
		State:               state,
		CodeChallenge:       challenge,
		CodeChallengeMethod: challengeMethod,
		ExpiresAt:           time.Now().Add(10 * time.Minute),
		CreatedAt:           time.Now(),
	}
	if err := p.db.Create(authCode).Error; err != nil {
		ctx.StopWithJSON(http.StatusInternalServerError, oauthError("server_error", "Failed to store authorization code"))
		return
	}

	q := url.Values{}
	q.Set("code", code)
	if state != "" {
		q.Set("state", state)
	}
	dest, err := url.Parse(redirectURI)
	if err != nil {
		ctx.StopWithJSON(http.StatusBadRequest, oauthError("invalid_request", "redirect_uri is malformed"))
		return
	}
	dest.RawQuery = appendQuery(dest.RawQuery, q.Encode())
	ctx.Redirect(dest.String(), http.StatusFound)
}

// renderConsentPage serves a minimal HTML consent screen. The frontend consent
// page is a later deliverable; this keeps the authorization flow usable today
// (and is what a real authorization server serves). The form posts back to the
// same endpoint and carries every original parameter so the POST can re-validate.
func (p *OAuthProvider) renderConsentPage(ctx iris.Context, client *model.OAuthClient, scope, redirectURI, state, challenge, challengeMethod string) {
	q := url.Values{}
	q.Set("client_id", client.ClientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("response_type", "code")
	if scope != "" {
		q.Set("scope", scope)
	}
	if state != "" {
		q.Set("state", state)
	}
	if challenge != "" {
		q.Set("code_challenge", challenge)
		q.Set("code_challenge_method", challengeMethod)
	}

	ctx.ContentType("text/html; charset=utf-8")
	ctx.StatusCode(http.StatusOK)
	ctx.WriteString("<!doctype html>" +
		"<html lang=\"zh\"><head><meta charset=\"utf-8\"><title>\u6388\u6743\u786e\u8ba4</title></head>" +
		"<body>" +
		"<h1>\u6388\u6743 " + htmlEscape(client.Name) + " \u8bbf\u95ee\u4f60\u7684\u8d26\u53f7\uff1f</h1>" +
		"<p>\u8be5\u5e94\u7528\u8bf7\u6c42\u4ee5\u4e0b\u6743\u9650\uff1a<code>" + htmlEscape(scope) + "</code></p>" +
		"<form method=\"post\" action=\"/api/v1/oauth/authorize\">" +
		"<input type=\"hidden\" name=\"client_id\" value=\"" + htmlEscape(client.ClientID) + "\">" +
		"<input type=\"hidden\" name=\"redirect_uri\" value=\"" + htmlEscape(redirectURI) + "\">" +
		"<input type=\"hidden\" name=\"response_type\" value=\"code\">" +
		"<input type=\"hidden\" name=\"scope\" value=\"" + htmlEscape(scope) + "\">" +
		"<input type=\"hidden\" name=\"state\" value=\"" + htmlEscape(state) + "\">" +
		"<input type=\"hidden\" name=\"code_challenge\" value=\"" + htmlEscape(challenge) + "\">" +
		"<input type=\"hidden\" name=\"code_challenge_method\" value=\"" + htmlEscape(challengeMethod) + "\">" +
		"<button type=\"submit\" name=\"approved\" value=\"true\">\u5141\u8bb8</button>" +
		"<button type=\"submit\" name=\"approved\" value=\"false\">\u62d2\u7edd</button>" +
		"</form></body></html>")
}

// ── Token Endpoint ───────────────────────────────────────────────────────────

// OAuth 令牌端点
// @Summary      OAuth 令牌端点
// @Description  以授权码或刷新令牌换取 opaque access token（RFC 6749 形状，非统一信封）。支持 PKCE 与 refresh_token 授予。
// @Tags         OAuth
// @Accept       application/x-www-form-urlencoded
// @Produce      json
// @Success      200  {object}  object
// @Router       /oauth/token [post]
// Token handles POST /api/v1/oauth/token.
// Authenticates the client and issues access tokens.
func (p *OAuthProvider) Token(ctx iris.Context) {
	grantType := ctx.FormValue("grant_type")
	if grantType == "" {
		ctx.StopWithJSON(http.StatusBadRequest, oauthError("invalid_request", "grant_type is required"))
		return
	}

	switch grantType {
	case "authorization_code":
		p.handleAuthorizationCodeGrant(ctx)
	case "client_credentials":
		p.handleClientCredentialsGrant(ctx)
	case "refresh_token":
		p.handleRefreshTokenGrant(ctx)
	default:
		ctx.StopWithJSON(http.StatusBadRequest, oauthError("unsupported_grant_type", "Supported grant types: authorization_code, client_credentials, refresh_token"))
		return
	}
}

func (p *OAuthProvider) handleAuthorizationCodeGrant(ctx iris.Context) {
	client, err := p.authenticateClient(ctx)
	if err != nil {
		ctx.StopWithJSON(http.StatusUnauthorized, oauthError("invalid_client", "Client authentication failed"))
		return
	}

	code := ctx.FormValue("code")
	if code == "" {
		ctx.StopWithJSON(http.StatusBadRequest, oauthError("invalid_request", "code is required"))
		return
	}

	var authCode model.OAuthAuthorize
	if err := p.db.Where("code = ? AND client_id = ? AND expires_at > ?", code, client.ClientID, time.Now()).First(&authCode).Error; err != nil {
		ctx.StopWithJSON(http.StatusBadRequest, oauthError("invalid_grant", "Invalid or expired authorization code"))
		return
	}
	if redirectURI := ctx.FormValue("redirect_uri"); authCode.RedirectURI != "" && redirectURI != authCode.RedirectURI {
		ctx.StopWithJSON(http.StatusBadRequest, oauthError("invalid_grant", "redirect_uri mismatch"))
		return
	}
	// State must match the one bound to the code at authorize time. A client that
	// presents a different state is rejected, which also blocks code-injection
	// where the attacker's redirect carried a mismatched state.
	if authCode.State != "" {
		if provided := ctx.FormValue("state"); provided != authCode.State {
			ctx.StopWithJSON(http.StatusBadRequest, oauthError("invalid_grant", "state mismatch"))
			return
		}
	}

	// PKCE: if the code was issued with a challenge, the verifier is mandatory
	// and must derive to the challenge.
	if authCode.CodeChallenge != "" {
		verifier := ctx.FormValue("code_verifier")
		if verifier == "" || !verifyPKCE(authCode.CodeChallengeMethod, authCode.CodeChallenge, verifier) {
			ctx.StopWithJSON(http.StatusBadRequest, oauthError("invalid_grant", "PKCE verification failed"))
			return
		}
	}

	// Delete the used authorization code (one-time use)
	p.db.Delete(&authCode)

	var user model.User
	if err := p.db.WithContext(ctx.Request().Context()).
		Where("id = ?", authCode.UserID).First(&user).Error; err != nil {
		ctx.StopWithJSON(http.StatusInternalServerError, oauthError("server_error", "Failed to look up user"))
		return
	}

	accessTokenStr, refreshTokenStr, err := p.issueOAuthAccessToken(ctx.Request().Context(), client.ClientID, user.ID, authCode.Scope, true)
	if err != nil {
		ctx.StopWithJSON(http.StatusInternalServerError, oauthError("server_error", "Failed to generate access token"))
		return
	}

	ctx.JSON(map[string]any{
		"access_token":  accessTokenStr,
		"token_type":    "Bearer",
		"expires_in":    int64(pkg.OAuthAccessTokenTTL.Seconds()),
		"refresh_token": refreshTokenStr,
		"scope":         authCode.Scope,
	})
}

func (p *OAuthProvider) handleClientCredentialsGrant(ctx iris.Context) {
	client, err := p.authenticateClient(ctx)
	if err != nil {
		ctx.StopWithJSON(http.StatusUnauthorized, oauthError("invalid_client", "Client authentication failed"))
		return
	}

	scope := ctx.FormValue("scope")
	allowed := map[string]bool{}
	for _, s := range splitScopes(client.Scopes) {
		allowed[s] = true
	}
	if len(allowed) == 0 {
		ctx.StopWithJSON(http.StatusBadRequest, oauthError("invalid_scope", "Client has no allowed scopes"))
		return
	}
	for _, s := range splitScopes(scope) {
		if !allowed[s] {
			ctx.StopWithJSON(http.StatusBadRequest, oauthError("invalid_scope", "Requested scope is not allowed"))
			return
		}
	}

	// Opaque access token bound to the client, not to a user. No refresh token
	// because there is no resource owner to re-authorize (per external-readiness spec).
	accessTokenStr, _, err := p.issueOAuthAccessToken(ctx.Request().Context(), client.ClientID, "", scope, false)
	if err != nil {
		ctx.StopWithJSON(http.StatusInternalServerError, oauthError("server_error", "Failed to generate access token"))
		return
	}

	ctx.JSON(map[string]any{
		"access_token": accessTokenStr,
		"token_type":   "Bearer",
		"expires_in":   int64(pkg.OAuthAccessTokenTTL.Seconds()),
		"scope":        scope,
	})
}

// handleRefreshTokenGrant rotates the refresh token: it mints a fresh access +
// refresh pair and revokes the row that owned the presented refresh token, so a
// stolen refresh cannot be replayed after it has been used.
func (p *OAuthProvider) handleRefreshTokenGrant(ctx iris.Context) {
	client, err := p.authenticateClient(ctx)
	if err != nil {
		ctx.StopWithJSON(http.StatusUnauthorized, oauthError("invalid_client", "Client authentication failed"))
		return
	}

	refreshToken := ctx.FormValue("refresh_token")
	if refreshToken == "" {
		ctx.StopWithJSON(http.StatusBadRequest, oauthError("invalid_request", "refresh_token is required"))
		return
	}

	row, err := lookupOAuthRefreshToken(ctx.Request().Context(), p.db, refreshToken)
	switch {
	case errors.Is(err, errOAuthTokenNotFound):
		ctx.StopWithJSON(http.StatusBadRequest, oauthError("invalid_grant", "Invalid refresh token"))
		return
	case errors.Is(err, errOAuthTokenRevoked):
		ctx.StopWithJSON(http.StatusBadRequest, oauthError("invalid_grant", "Refresh token revoked"))
		return
	case errors.Is(err, errOAuthTokenExpired):
		ctx.StopWithJSON(http.StatusBadRequest, oauthError("invalid_grant", "Refresh token expired"))
		return
	case err != nil:
		ctx.StopWithJSON(http.StatusInternalServerError, oauthError("server_error", "Failed to look up refresh token"))
		return
	}
	if row.ClientID != client.ClientID {
		ctx.StopWithJSON(http.StatusBadRequest, oauthError("invalid_grant", "Refresh token was not issued to this client"))
		return
	}

	// Rotate: revoke the old row, then issue a new token pair under the same client + user.
	if err := revokeOAuthTokenByRefresh(ctx.Request().Context(), p.db, refreshToken); err != nil {
		ctx.StopWithJSON(http.StatusInternalServerError, oauthError("server_error", "Failed to revoke old refresh token"))
		return
	}

	accessTokenStr, refreshTokenStr, err := p.issueOAuthAccessToken(ctx.Request().Context(), client.ClientID, row.UserID, row.Scope, true)
	if err != nil {
		ctx.StopWithJSON(http.StatusInternalServerError, oauthError("server_error", "Failed to generate access token"))
		return
	}

	ctx.JSON(map[string]any{
		"access_token":  accessTokenStr,
		"token_type":    "Bearer",
		"expires_in":    int64(pkg.OAuthAccessTokenTTL.Seconds()),
		"refresh_token": refreshTokenStr,
		"scope":         row.Scope,
	})
}

// ── Userinfo Endpoint ────────────────────────────────────────────────────────

// OAuth 用户信息端点
// @Summary      OAuth 用户信息端点
// @Description  以 Bearer access token 读取资源拥有者声明，按 token 的 scope 收窄（缺 email scope 不返回 email）。
// @Tags         OAuth
// @Produce      json
// @Security     BearerAuth
// @Success      200  {object}  object
// @Failure      401  {object}  pkg.Response
// @Router       /oauth/userinfo [get]
// @Router       /oauth/userinfo [post]
// Userinfo handles GET|POST /api/v1/oauth/userinfo.
// Accepts a Bearer access token and returns the resource owner's claims,
// narrowed by the token's scope via the shared userinfoClaims helper.
func (p *OAuthProvider) Userinfo(ctx iris.Context) {
	authHeader := ctx.GetHeader("Authorization")
	tokenStr := parseBearerToken(authHeader)
	if tokenStr == "" {
		ctx.StopWithJSON(http.StatusUnauthorized, oauthError("invalid_token", "Missing or invalid Authorization header"))
		return
	}

	row, err := lookupOAuthAccessToken(ctx.Request().Context(), p.db, tokenStr)
	if err != nil || row.UserID == "" {
		ctx.StopWithJSON(http.StatusUnauthorized, oauthError("invalid_token", "Invalid or expired token"))
		return
	}

	var user model.User
	if err := p.db.WithContext(ctx.Request().Context()).Where("id = ?", row.UserID).First(&user).Error; err != nil {
		ctx.StopWithJSON(http.StatusUnauthorized, oauthError("invalid_token", "Invalid or expired token"))
		return
	}

	claims := userinfoClaims(&user, row.Scope)
	if issuer := requestIssuer(ctx); issuer != "" {
		claims["iss"] = issuer
	}
	ctx.JSON(claims)
}

// ── Grant management (account, protected) ─────────────────────────────────────

// OAuth 授权列表
// @Summary      我的 OAuth 授权列表
// @Description  列出当前用户已授予的第三方客户端授权。
// @Tags         OAuth
// @Produce      json
// @Security     BearerAuth
// @Success      200  {object}  pkg.Response
// @Router       /oauth/grants/list [post]
// ListGrants handles POST /api/v1/oauth/grants/list (current user).
func (p *OAuthProvider) ListGrants(ctx iris.Context) {
	userID := ctx.Values().GetString(pkg.CtxUserID)
	if userID == "" {
		pkg.Fail(ctx, pkg.TOKEN_NOT_EXIST)
		return
	}
	var grants []model.OAuthGrant
	if err := p.db.Where("user_id = ?", userID).Order("created_at DESC").Find(&grants).Error; err != nil {
		pkg.Fail(ctx, pkg.INTERNAL_ERROR, "授权列表读取失败")
		return
	}
	// Join client names for display.
	type grantView struct {
		ClientID string `json:"client_id"`
		Name     string `json:"name"`
		Scope    string `json:"scope"`
	}
	views := make([]grantView, 0, len(grants))
	for _, g := range grants {
		var client model.OAuthClient
		p.db.Where("client_id = ?", g.ClientID).First(&client)
		views = append(views, grantView{ClientID: g.ClientID, Name: client.Name, Scope: g.Scope})
	}
	pkg.Success(ctx, views)
}

// OAuth 撤销授权
// @Summary      撤销某客户端的 OAuth 授权
// @Description  撤销当前用户对一个第三方客户端的授权；下一次 authorize 会重新展示同意页。
// @Tags         OAuth
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        client_id body string true "客户端 ID"
// @Success      200  {object}  pkg.Response
// @Router       /oauth/grants/{clientId}/revoke [post]
// RevokeGrant handles POST /api/v1/oauth/grants/{clientId}/revoke (current user).
func (p *OAuthProvider) RevokeGrant(ctx iris.Context) {
	userID := ctx.Values().GetString(pkg.CtxUserID)
	if userID == "" {
		pkg.Fail(ctx, pkg.TOKEN_NOT_EXIST)
		return
	}
	clientID := ctx.Params().Get("clientId")
	if clientID == "" {
		pkg.Fail(ctx, pkg.INVALID_PARAMS, "client_id 无效")
		return
	}
	if err := p.db.Where("user_id = ? AND client_id = ?", userID, clientID).Delete(&model.OAuthGrant{}).Error; err != nil {
		pkg.Fail(ctx, pkg.INTERNAL_ERROR, "撤销授权失败")
		return
	}
	pkg.Success(ctx, map[string]any{"message": "Grant revoked"})
}

// ── Token Revocation ────────────────────────────────────────────────────────

// OAuth 令牌撤销
// @Summary      OAuth 令牌撤销
// @Description  撤销一枚 access token 或 refresh token（RFC 7009）。
// @Tags         OAuth
// @Accept       application/x-www-form-urlencoded
// @Produce      json
// @Success      200  {object}  object
// @Router       /oauth/revoke [post]
// Revoke handles POST /api/v1/oauth/revoke (RFC 7009).
func (p *OAuthProvider) Revoke(ctx iris.Context) {
	client, err := p.authenticateClient(ctx)
	if err != nil {
		ctx.StopWithJSON(http.StatusUnauthorized, oauthError("invalid_client", "Client authentication failed"))
		return
	}

	tokenStr := ctx.FormValue("token")
	if tokenStr == "" {
		ctx.StopWithJSON(http.StatusBadRequest, oauthError("invalid_request", "token is required"))
		return
	}

	// Refresh tokens live in a separate column; route the revocation there by
	// token prefix so a refresh token cannot be confused with an access token.
	if strings.HasPrefix(tokenStr, oauthRefreshTokenPrefix) {
		err = revokeOAuthTokenByRefresh(ctx.Request().Context(), p.db, tokenStr)
	} else {
		// Opaque tokens carry no structure, so revoke by digest. Unknown tokens
		// still return 200 per RFC 7009 §2.2: the endpoint must not be usable to
		// probe whether a token exists.
		err = p.db.WithContext(ctx.Request().Context()).Model(&model.OAuthToken{}).
			Where("access_token = ? AND client_id = ?", hashOAuthToken(tokenStr), client.ClientID).
			Update("revoked", true).Error
	}
	if err != nil {
		ctx.StopWithJSON(http.StatusInternalServerError, oauthError("server_error", "Failed to revoke token"))
		return
	}

	ctx.StatusCode(http.StatusOK)
}

// ── Helpers ─────────────────────────────────────────────────────────────────

// authenticateClient extracts and validates client credentials from the request.
// Supports HTTP Basic auth and form-encoded body params.
func (p *OAuthProvider) authenticateClient(ctx iris.Context) (*model.OAuthClient, error) {
	clientID, clientSecret, ok := ctx.Request().BasicAuth()
	if !ok {
		clientID = ctx.FormValue("client_id")
		clientSecret = ctx.FormValue("client_secret")
	}
	if clientID == "" || clientSecret == "" {
		return nil, ErrInvalidClient
	}

	var client model.OAuthClient
	if err := p.db.Where("client_id = ?", clientID).First(&client).Error; err != nil {
		return nil, ErrInvalidClient
	}
	if err := bcrypt.CompareHashAndPassword([]byte(client.ClientSecret), []byte(clientSecret)); err != nil {
		return nil, ErrInvalidClient
	}
	return &client, nil
}

func splitScopes(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' || r == '\t' })
}

// mergeScopes returns the union of two space/comma-separated scope strings.
func mergeScopes(a, b string) string {
	set := map[string]bool{}
	var out []string
	for _, s := range append(splitScopes(a), splitScopes(b)...) {
		if s == "" || set[s] {
			continue
		}
		set[s] = true
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

func clientAllowsRedirect(raw, redirectURI string) bool {
	var uris []string
	if err := json.Unmarshal([]byte(raw), &uris); err != nil {
		return false
	}
	for _, uri := range uris {
		if strings.TrimSpace(uri) == redirectURI {
			return true
		}
	}
	return false
}

// verifyPKCE checks a PKCE code_verifier against the stored challenge.
func verifyPKCE(method, challenge, verifier string) bool {
	if verifier == "" {
		return false
	}
	if method == "plain" {
		return verifier == challenge
	}
	// S256 (default): BASE64URL(SHA256(verifier)) == challenge
	sum := sha256.Sum256([]byte(verifier))
	derived := base64.RawURLEncoding.EncodeToString(sum[:])
	return derived == challenge
}

// requestIssuer 由请求推导本服务的 issuer（"<scheme>://<host>"）。
//
// 两个坑：
//  1. iris 的 ctx.Scheme() **自带 "://"**（见 context.GetScheme），再拼一次会得到
//     "http://://host"。iss 是依赖方与 discovery 比对用的字段，拼错会让它们
//     静默拒收，而本地调试时只表现为「字段看起来怪」。
//  2. Host 为空时（测试直连、或代理剥离 Host 头）返回空串而不是半截 "http://"：
//     半截 issuer 比没有 issuer 更糟——它看起来像个合法值，会被人写进配置。
func requestIssuer(ctx iris.Context) string {
	host := ctx.Host()
	if host == "" {
		return ""
	}
	return ctx.Scheme() + host
}

func appendQuery(existing, addition string) string {
	if existing == "" {
		return addition
	}
	return existing + "&" + addition
}

func htmlEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\"", "&quot;", "'", "&#39;")
	return r.Replace(s)
}

// randomString generates a hex-encoded random string of n bytes (result length = n*2).
func randomString(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic("crypto/rand.Read failed: " + err.Error())
	}
	return hex.EncodeToString(b)
}

// oauthError builds a standard OAuth 2.0 error response body.
func oauthError(errCode, description string) map[string]any {
	return map[string]any{
		"error":             errCode,
		"error_description": description,
	}
}

// ErrInvalidClient is returned when client authentication fails.
var ErrInvalidClient = &clientAuthError{}

type clientAuthError struct{}

func (e *clientAuthError) Error() string { return "invalid client credentials" }
