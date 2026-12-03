package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"feedchamber/internal/model"

	"github.com/iris-contrib/httpexpect/v2"
	"github.com/kataras/iris/v12"
	"github.com/kataras/iris/v12/httptest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// setupTestDB creates an in-memory SQLite database and migrates OAuth models.
func testHashedSecret(t *testing.T) string {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte("test-client-secret"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	return string(hash)
}

func setupTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	// OAuthGrant 必须一起迁移：authorize 会查它决定是否跳过同意页，
	// 缺表时表现为 500「Failed to check authorization grant」。
	err = db.AutoMigrate(
		&model.OAuthClient{}, &model.OAuthAuthorize{}, &model.OAuthToken{},
		&model.OAuthGrant{}, &model.User{},
	)
	require.NoError(t, err)
	return db
}

// newTestProvider creates an OAuthProvider backed by a test DB.
func newTestProvider(t *testing.T, db *gorm.DB) *OAuthProvider {
	t.Helper()
	return NewOAuthProvider(Deps{DB: db})
}

// newTestApp creates an Iris app with the provider routes registered for testing.
func newTestApp(t *testing.T, db *gorm.DB) *iris.Application {
	t.Helper()
	p := newTestProvider(t, db)

	app := iris.New()
	// Simulate the gateway credential middleware: set user context values for
	// the protected routes.
	app.Use(func(ctx iris.Context) {
		ctx.Values().Set("username", "admin")
		ctx.Values().Set("user_uuid", "test-user-ulid")
		ctx.Values().Set("user_role", "admin")
		ctx.Next()
	})

	// Register provider routes matching the real router pattern
	v1 := app.Party("/api/v1")
	v1.Post("/oauth/clients", p.RegisterClient)
	v1.Post("/oauth/clients/list", p.ListClients)
	v1.Post("/oauth/clients/{id}/update", p.UpdateClient)
	v1.Post("/oauth/clients/{id}/reset-secret", p.ResetClientSecret)
	v1.Post("/oauth/clients/{id}/delete", p.DeleteClient)
	v1.Get("/oauth/authorize", p.Authorize)
	v1.Post("/oauth/authorize", p.Authorize)
	v1.Post("/oauth/token", p.Token)
	v1.Post("/oauth/revoke", p.Revoke)

	return app
}

// ── RegisterClient tests ─────────────────────────────────────────────────────

func TestOAuthProvider_RegisterClient_Success(t *testing.T) {
	db := setupTestDB(t)
	app := newTestApp(t, db)

	e := httptest.New(t, app)
	resp := e.POST("/api/v1/oauth/clients").
		WithJSON(map[string]any{
			"name":          "Test App",
			"redirect_uris": `["https://example.com/callback"]`,
			"scopes":        "read write",
		}).
		Expect().
		Status(http.StatusOK).
		JSON().Object()

	resp.Value("code").Number().IsEqual(0)
	resp.Value("data").Object().Value("name").String().IsEqual("Test App")
	resp.Value("data").Object().Value("client_id").String().NotEmpty()
	resp.Value("data").Object().Value("client_secret").String().NotEmpty()

	// Verify the client was stored in DB
	var count int64
	db.Model(&model.OAuthClient{}).Count(&count)
	assert.Equal(t, int64(1), count)

	// The issued secret must be usable: bcrypt's 72-byte input limit used to
	// break every registration (the secret was 80 hex chars).
	secret := resp.Value("data").Object().Value("client_secret").String().Raw()
	clientID := resp.Value("data").Object().Value("client_id").String().Raw()

	tokenApp := iris.New()
	tokenApp.Post("/token", newTestProvider(t, db).Token)
	e2 := httptest.New(t, tokenApp)
	e2.POST("/token").
		WithFormField("grant_type", "client_credentials").
		WithFormField("client_id", clientID).
		WithFormField("client_secret", secret).
		WithFormField("scope", "read").
		Expect().Status(http.StatusOK)
}

func TestOAuthProvider_RegisterClient_MissingName(t *testing.T) {
	db := setupTestDB(t)
	app := newTestApp(t, db)

	e := httptest.New(t, app)
	e.POST("/api/v1/oauth/clients").
		WithJSON(map[string]any{
			"redirect_uris": `["https://example.com/callback"]`,
		}).
		Expect().
		Status(http.StatusBadRequest).
		JSON().Object().
		Value("code").Number().IsEqual(2001)
}

func TestOAuthProvider_RegisterClient_InvalidBody(t *testing.T) {
	db := setupTestDB(t)
	app := newTestApp(t, db)

	e := httptest.New(t, app)
	e.POST("/api/v1/oauth/clients").
		WithText("not json").
		WithHeader("Content-Type", "application/json").
		Expect().
		Status(http.StatusBadRequest)
}

func TestOAuthProvider_RegisterClient_InvalidRedirectURIs(t *testing.T) {
	db := setupTestDB(t)
	app := newTestApp(t, db)

	e := httptest.New(t, app)
	e.POST("/api/v1/oauth/clients").
		WithJSON(map[string]any{
			"name":          "Test App",
			"redirect_uris": "not-json",
		}).
		Expect().
		Status(http.StatusBadRequest).
		JSON().Object().
		Value("code").Number().IsEqual(2001)
}

func TestOAuthProvider_ListClients_Success(t *testing.T) {
	db := setupTestDB(t)
	require.NoError(t, db.Create(&model.OAuthClient{
		ClientID:     "list-client",
		ClientSecret: "hashed",
		Name:         "List App",
		RedirectURIs: `["https://example.com/callback"]`,
		Scopes:       "read",
		CreatedAt:    time.Now().Unix(),
	}).Error)
	app := newTestApp(t, db)

	e := httptest.New(t, app)
	resp := e.POST("/api/v1/oauth/clients/list").
		WithJSON(map[string]any{}).
		Expect().
		Status(http.StatusOK).
		JSON().Object()
	resp.Value("code").Number().IsEqual(0)
	resp.Value("data").Array().Length().IsEqual(1)
	resp.Value("data").Array().First().Object().Value("client_id").String().IsEqual("list-client")
}

func TestOAuthProvider_DeleteClient_Success(t *testing.T) {
	db := setupTestDB(t)
	client := &model.OAuthClient{
		ClientID:     "delete-client",
		ClientSecret: "hashed",
		Name:         "Delete App",
		RedirectURIs: `["https://example.com/callback"]`,
		CreatedAt:    time.Now().Unix(),
	}
	require.NoError(t, db.Create(client).Error)
	app := newTestApp(t, db)

	e := httptest.New(t, app)
	e.POST("/api/v1/oauth/clients/" + fmt.Sprint(client.ID) + "/delete").
		WithJSON(map[string]any{}).
		Expect().
		Status(http.StatusOK)
	var count int64
	require.NoError(t, db.Model(&model.OAuthClient{}).Count(&count).Error)
	assert.Equal(t, int64(0), count)
}

// ── Authorize tests ─────────────────────────────────────────────────────────

// 已登录 + 无既有授权 → 渲染同意页（不是直接发码）。
//
// 授权码流程必须经过资源拥有者的显式同意，否则任何客户端只要把浏览器导航到
// /oauth/authorize 就能拿到访问令牌——那等于没有授权这一步。
func TestOAuthProvider_Authorize_Success(t *testing.T) {
	db := setupTestDB(t)
	p := newTestProvider(t, db)

	client := &model.OAuthClient{
		ClientID:     "test-client-id",
		ClientSecret: testHashedSecret(t),
		Name:         "Test App",
		RedirectURIs: `["https://example.com/callback"]`,
		Scopes:       "read write",
		CreatedAt:    0,
	}
	require.NoError(t, db.Create(client).Error)

	app := iris.New()
	app.Use(func(ctx iris.Context) {
		ctx.Values().Set("username", "testuser")
		ctx.Values().Set("user_uuid", "test-user-ulid")
		ctx.Values().Set("user_role", "user")
		ctx.Next()
	})
	app.Get("/authorize", p.Authorize)
	app.Post("/authorize", p.Authorize)

	e := httptest.New(t, app)

	// 无既有授权：GET 返回同意页，且不得颁发授权码。
	e.GET("/authorize").
		WithQuery("response_type", "code").
		WithQuery("client_id", "test-client-id").
		WithQuery("redirect_uri", "https://example.com/callback").
		WithQuery("state", "xyz123").
		WithQuery("scope", "read").
		Expect().
		Status(http.StatusOK).
		ContentType("text/html", "utf-8")

	var codes int64
	require.NoError(t, db.Model(&model.OAuthAuthorize{}).Count(&codes).Error)
	assert.Zero(t, codes, "同意前不得落授权码")
}

// 同意后以 302 回跳 redirect_uri?code=...&state=...（RFC 6749 §4.1.2）。
func TestOAuthProvider_Authorize_ConsentRedirects(t *testing.T) {
	db := setupTestDB(t)
	p := newTestProvider(t, db)

	client := &model.OAuthClient{
		ClientID:     "test-client-id",
		ClientSecret: testHashedSecret(t),
		Name:         "Test App",
		RedirectURIs: `["https://example.com/callback"]`,
		Scopes:       "read write",
	}
	require.NoError(t, db.Create(client).Error)

	app := iris.New()
	app.Use(func(ctx iris.Context) {
		ctx.Values().Set("username", "testuser")
		ctx.Values().Set("user_uuid", "test-user-ulid")
		ctx.Values().Set("user_role", "user")
		ctx.Next()
	})
	app.Post("/authorize", p.Authorize)

	e := httptest.New(t, app)
	// DontFollowRedirects：httpexpect 默认会跟随 302，那样断言到的是回跳目标
	// 的 404，而不是我们真正要验的 Location 头。
	resp := e.POST("/authorize").
		WithRedirectPolicy(httpexpect.DontFollowRedirects).
		WithFormField("response_type", "code").
		WithFormField("client_id", "test-client-id").
		WithFormField("redirect_uri", "https://example.com/callback").
		WithFormField("state", "xyz123").
		WithFormField("scope", "read").
		WithFormField("approved", "true").
		Expect().
		Status(http.StatusFound)

	loc := resp.Header("Location").Raw()
	require.Contains(t, loc, "https://example.com/callback?", "必须回跳登记过的 redirect_uri")
	require.Contains(t, loc, "code=", "回跳必须携带授权码")
	require.Contains(t, loc, "state=xyz123", "state 必须原样带回")

	// 授权码落库并绑定 state（兑换时比对）。
	var stored model.OAuthAuthorize
	require.NoError(t, db.First(&stored).Error)
	assert.Equal(t, "xyz123", stored.State)
	assert.Equal(t, "test-user-ulid", stored.UserID)

	// 同意被记录，后续 authorize 可跳过同意页。
	var grants int64
	require.NoError(t, db.Model(&model.OAuthGrant{}).Count(&grants).Error)
	assert.Equal(t, int64(1), grants)
}

func TestOAuthProvider_Authorize_RejectsUnknownRedirectURI(t *testing.T) {
	db := setupTestDB(t)
	p := newTestProvider(t, db)
	client := &model.OAuthClient{
		ClientID:     "test-client-id",
		ClientSecret: testHashedSecret(t),
		Name:         "Test App",
		RedirectURIs: `["https://example.com/callback"]`,
		CreatedAt:    0,
	}
	require.NoError(t, db.Create(client).Error)

	app := iris.New()
	app.Use(func(ctx iris.Context) {
		ctx.Values().Set("username", "testuser")
		ctx.Values().Set("user_uuid", "test-user-ulid")
		ctx.Values().Set("user_role", "user")
		ctx.Next()
	})
	app.Get("/authorize", p.Authorize)

	e := httptest.New(t, app)
	e.GET("/authorize").
		WithQuery("response_type", "code").
		WithQuery("client_id", "test-client-id").
		WithQuery("redirect_uri", "https://evil.example/callback").
		Expect().
		Status(http.StatusBadRequest).
		JSON().Object().
		Value("error").String().IsEqual("invalid_request")
}

func TestOAuthProvider_Authorize_InvalidClient(t *testing.T) {
	db := setupTestDB(t)
	p := newTestProvider(t, db)

	app := iris.New()
	app.Use(func(ctx iris.Context) {
		ctx.Values().Set("username", "testuser")
		ctx.Values().Set("user_uuid", "test-user-ulid")
		ctx.Values().Set("user_role", "user")
		ctx.Next()
	})
	app.Get("/authorize", p.Authorize)

	e := httptest.New(t, app)
	e.GET("/authorize").
		WithQuery("response_type", "code").
		WithQuery("client_id", "nonexistent-client").
		Expect().
		Status(http.StatusBadRequest).
		JSON().Object().
		Value("error").String().IsEqual("invalid_client")
}

func TestOAuthProvider_Authorize_MissingClientID(t *testing.T) {
	db := setupTestDB(t)
	p := newTestProvider(t, db)

	app := iris.New()
	app.Use(func(ctx iris.Context) {
		ctx.Values().Set("username", "testuser")
		ctx.Values().Set("user_uuid", "test-user-ulid")
		ctx.Values().Set("user_role", "user")
		ctx.Next()
	})
	app.Get("/authorize", p.Authorize)

	e := httptest.New(t, app)
	e.GET("/authorize").
		WithQuery("response_type", "code").
		Expect().
		Status(http.StatusBadRequest).
		JSON().Object().
		Value("error").String().IsEqual("invalid_request")
}

// 未登录时以 302 引导到登录页，并带上回跳目标（而不是裸 401）。
//
// 授权端点是被浏览器导航过来的：返回一个 JSON 401 会把第三方用户卡在
// 一个白屏上，正确做法是把他送到登录页，登录后回到这里继续授权。
func TestOAuthProvider_Authorize_NoAuth(t *testing.T) {
	db := setupTestDB(t)
	p := newTestProvider(t, db)

	client := &model.OAuthClient{
		ClientID:     "test-client-id",
		ClientSecret: testHashedSecret(t),
		Name:         "Test App",
		RedirectURIs: `["https://example.com/callback"]`,
	}
	require.NoError(t, db.Create(client).Error)

	app := iris.New()
	// No auth middleware — user_uuid will be empty
	app.Get("/authorize", p.Authorize)

	e := httptest.New(t, app)
	resp := e.GET("/authorize").
		WithRedirectPolicy(httpexpect.DontFollowRedirects).
		WithQuery("response_type", "code").
		WithQuery("client_id", "test-client-id").
		WithQuery("redirect_uri", "https://example.com/callback").
		WithQuery("state", "xyz123").
		Expect().
		Status(http.StatusFound)

	loc := resp.Header("Location").Raw()
	assert.Contains(t, loc, "/login", "未登录必须引导到登录页")
	assert.Contains(t, loc, "redirect=", "必须带上回跳目标，否则登录后丢失授权上下文")
}

// ── Token tests ─────────────────────────────────────────────────────────────

func TestOAuthProvider_Token_AuthorizationCode_Success(t *testing.T) {
	db := setupTestDB(t)
	p := newTestProvider(t, db)

	// Pre-register a client
	client := &model.OAuthClient{
		ClientID:     "test-client-id",
		ClientSecret: testHashedSecret(t),
		Name:         "Test App",
		Scopes:       "read write",
	}
	require.NoError(t, db.Create(client).Error)

	// Create a test user (the token row is bound to their id)
	user := &model.User{
		ID:       "test-user-ulid",
		Username: "testuser",
		Email:    "testuser@example.com",
		Role:     "user",
	}
	require.NoError(t, db.Create(user).Error)

	// Create an authorization code
	authCode := &model.OAuthAuthorize{
		Code:      "test-auth-code",
		ClientID:  "test-client-id",
		UserID:    "test-user-ulid",
		Scope:     "read",
		ExpiresAt: time.Now().Add(10 * time.Minute),
	}
	require.NoError(t, db.Create(authCode).Error)

	app := iris.New()
	app.Post("/token", p.Token)

	e := httptest.New(t, app)
	resp := e.POST("/token").
		WithFormField("grant_type", "authorization_code").
		WithFormField("code", "test-auth-code").
		WithFormField("client_id", "test-client-id").
		WithFormField("client_secret", "test-client-secret").
		Expect().
		Status(http.StatusOK).
		JSON().Object()

	raw := resp.Value("access_token").String().Raw()
	assert.True(t, strings.HasPrefix(raw, oauthAccessTokenPrefix), "access token must be opaque, got %q", raw)
	resp.Value("token_type").String().IsEqual("Bearer")
	resp.Value("scope").String().IsEqual("read")
	// 授权码流程必须签发 refresh token，否则第三方每 24h 就要把用户重新拉回授权页。
	refreshRaw := resp.Value("refresh_token").String().Raw()
	assert.True(t, strings.HasPrefix(refreshRaw, oauthRefreshTokenPrefix), "refresh token must be opaque, got %q", refreshRaw)

	var row model.OAuthToken
	require.NoError(t, db.Where("access_token = ?", hashOAuthToken(raw)).First(&row).Error)
	assert.Equal(t, "test-user-ulid", row.UserID)
	assert.Equal(t, "test-client-id", row.ClientID)

	// Authorization codes are one-time use.
	var remaining int64
	require.NoError(t, db.Model(&model.OAuthAuthorize{}).Where("code = ?", "test-auth-code").Count(&remaining).Error)
	assert.Zero(t, remaining)
}

func TestOAuthProvider_Token_AuthorizationCode_InvalidCode(t *testing.T) {
	db := setupTestDB(t)
	p := newTestProvider(t, db)

	client := &model.OAuthClient{
		ClientID:     "test-client-id",
		ClientSecret: testHashedSecret(t),
		Name:         "Test App",
		Scopes:       "read write",
	}
	require.NoError(t, db.Create(client).Error)

	app := iris.New()
	app.Post("/token", p.Token)

	e := httptest.New(t, app)
	e.POST("/token").
		WithFormField("grant_type", "authorization_code").
		WithFormField("code", "nonexistent-code").
		WithFormField("client_id", "test-client-id").
		WithFormField("client_secret", "test-client-secret").
		Expect().
		Status(http.StatusBadRequest).
		JSON().Object().
		Value("error").String().IsEqual("invalid_grant")
}

func TestOAuthProvider_Token_ClientCredentials_Success(t *testing.T) {
	db := setupTestDB(t)
	p := newTestProvider(t, db)

	client := &model.OAuthClient{
		ClientID:     "test-client-id",
		ClientSecret: testHashedSecret(t),
		Name:         "Test App",
		Scopes:       "read write",
	}
	require.NoError(t, db.Create(client).Error)

	app := iris.New()
	app.Post("/token", p.Token)

	e := httptest.New(t, app)
	resp := e.POST("/token").
		WithFormField("grant_type", "client_credentials").
		WithFormField("client_id", "test-client-id").
		WithFormField("client_secret", "test-client-secret").
		WithFormField("scope", "read write").
		Expect().
		Status(http.StatusOK).
		JSON().Object()

	raw := resp.Value("access_token").String().Raw()
	assert.True(t, strings.HasPrefix(raw, oauthAccessTokenPrefix), "access token must be opaque, got %q", raw)
	resp.Value("token_type").String().IsEqual("Bearer")
	resp.Value("scope").String().IsEqual("read write")
	// No refresh token is issued: the provider has no refresh_token grant.
	resp.NotContainsKey("refresh_token")

	// The plaintext is never stored; only its digest is.
	var row model.OAuthToken
	require.NoError(t, db.Where("access_token = ?", hashOAuthToken(raw)).First(&row).Error)
	assert.Empty(t, row.UserID, "client_credentials token is not bound to a user")
	assert.Equal(t, "read write", row.Scope)
	assert.False(t, row.Revoked)
	assert.True(t, row.ExpiresAt.After(time.Now()))
}

func TestOAuthProvider_Token_ClientCredentials_InvalidScope(t *testing.T) {
	db := setupTestDB(t)
	p := newTestProvider(t, db)

	client := &model.OAuthClient{
		ClientID:     "test-client-id",
		ClientSecret: testHashedSecret(t),
		Name:         "Test App",
		Scopes:       "read",
	}
	require.NoError(t, db.Create(client).Error)

	app := iris.New()
	app.Post("/token", p.Token)

	e := httptest.New(t, app)
	e.POST("/token").
		WithFormField("grant_type", "client_credentials").
		WithFormField("client_id", "test-client-id").
		WithFormField("client_secret", "test-client-secret").
		WithFormField("scope", "write").
		Expect().
		Status(http.StatusBadRequest).
		JSON().Object().
		Value("error").String().IsEqual("invalid_scope")
}

func TestOAuthProvider_Token_InvalidClient(t *testing.T) {
	db := setupTestDB(t)
	p := newTestProvider(t, db)

	app := iris.New()
	app.Post("/token", p.Token)

	e := httptest.New(t, app)
	e.POST("/token").
		WithFormField("grant_type", "client_credentials").
		WithFormField("client_id", "bad-client").
		WithFormField("client_secret", "bad-secret").
		Expect().
		Status(http.StatusUnauthorized)
}

func TestOAuthProvider_Token_UnsupportedGrantType(t *testing.T) {
	db := setupTestDB(t)
	p := newTestProvider(t, db)

	app := iris.New()
	app.Post("/token", p.Token)

	e := httptest.New(t, app)
	e.POST("/token").
		WithFormField("grant_type", "password").
		Expect().
		Status(http.StatusBadRequest).
		JSON().Object().
		Value("error").String().IsEqual("unsupported_grant_type")
}

func TestOAuthProvider_Token_MissingGrantType(t *testing.T) {
	db := setupTestDB(t)
	p := newTestProvider(t, db)

	app := iris.New()
	app.Post("/token", p.Token)

	e := httptest.New(t, app)
	e.POST("/token").
		Expect().
		Status(http.StatusBadRequest).
		JSON().Object().
		Value("error").String().IsEqual("invalid_request")
}

// ── Revoke tests ────────────────────────────────────────────────────────────

func TestOAuthProvider_Revoke_Success(t *testing.T) {
	db := setupTestDB(t)
	p := newTestProvider(t, db)

	client := &model.OAuthClient{
		ClientID:     "test-client-id",
		ClientSecret: testHashedSecret(t),
		Name:         "Test App",
	}
	require.NoError(t, db.Create(client).Error)

	// Issue a real opaque token (the plaintext is what the client would hold;
	// only its digest is stored).
	tokenStr, hash, err := newOAuthAccessToken()
	require.NoError(t, err)

	tokenRecord := &model.OAuthToken{
		ClientID:  "test-client-id",
		UserID:    "test-user-ulid",
		TokenHash: hash,
		Scope:     "read",
		ExpiresAt: time.Now().Add(time.Hour),
	}
	require.NoError(t, db.Create(tokenRecord).Error)

	app := iris.New()
	app.Post("/revoke", p.Revoke)

	e := httptest.New(t, app)
	e.POST("/revoke").
		WithFormField("token", tokenStr).
		WithFormField("client_id", "test-client-id").
		WithFormField("client_secret", "test-client-secret").
		Expect().
		Status(http.StatusOK)

	// Verify the token was marked as revoked
	var revokedToken model.OAuthToken
	err = db.Where("access_token = ?", hash).First(&revokedToken).Error
	require.NoError(t, err)
	assert.True(t, revokedToken.Revoked)
}

func TestOAuthProvider_Revoke_InvalidToken(t *testing.T) {
	db := setupTestDB(t)
	p := newTestProvider(t, db)

	client := &model.OAuthClient{
		ClientID:     "test-client-id",
		ClientSecret: testHashedSecret(t),
		Name:         "Test App",
	}
	require.NoError(t, db.Create(client).Error)

	app := iris.New()
	app.Post("/revoke", p.Revoke)

	e := httptest.New(t, app)
	// Per RFC 7009 §2.2, revoking an invalid token still returns 200
	e.POST("/revoke").
		WithFormField("token", "invalid-token-string").
		WithFormField("client_id", "test-client-id").
		WithFormField("client_secret", "test-client-secret").
		Expect().
		Status(http.StatusOK)
}

func TestOAuthProvider_Revoke_MissingToken(t *testing.T) {
	db := setupTestDB(t)
	p := newTestProvider(t, db)

	client := &model.OAuthClient{
		ClientID:     "test-client-id",
		ClientSecret: testHashedSecret(t),
		Name:         "Test App",
	}
	require.NoError(t, db.Create(client).Error)

	app := iris.New()
	app.Post("/revoke", p.Revoke)

	e := httptest.New(t, app)
	e.POST("/revoke").
		WithFormField("client_id", "test-client-id").
		WithFormField("client_secret", "test-client-secret").
		Expect().
		Status(http.StatusBadRequest)
}

// ── Helper tests ────────────────────────────────────────────────────────────

func TestRandomString_Length(t *testing.T) {
	s := randomString(16)
	assert.Equal(t, 32, len(s)) // hex encoding doubles length
	s2 := randomString(32)
	assert.Equal(t, 64, len(s2))
	assert.NotEqual(t, s, s2)
}

func TestNewOAuthAccessToken_Format(t *testing.T) {
	raw, hash, err := newOAuthAccessToken()
	require.NoError(t, err)

	assert.True(t, strings.HasPrefix(raw, oauthAccessTokenPrefix))
	assert.Greater(t, len(raw), len(oauthAccessTokenPrefix)+30)
	assert.Equal(t, 64, len(hash), "stored digest is sha256 hex")
	assert.Equal(t, hash, hashOAuthToken(raw), "hash must be deterministic")
	assert.NotEqual(t, raw, hash, "plaintext and digest must differ")

	raw2, hash2, err := newOAuthAccessToken()
	require.NoError(t, err)
	assert.NotEqual(t, raw, raw2)
	assert.NotEqual(t, hash, hash2)
}

func TestOAuthError(t *testing.T) {
	errResp := oauthError("invalid_client", "Bad credentials")
	assert.Equal(t, "invalid_client", errResp["error"])
	assert.Equal(t, "Bad credentials", errResp["error_description"])
}

func TestErrInvalidClient(t *testing.T) {
	err := ErrInvalidClient
	assert.Equal(t, "invalid client credentials", err.Error())
}

// ── 7.2 PKCE ────────────────────────────────────────────────────────────────

// 带 challenge 的授权码必须凭 verifier 兑换；无 verifier 直接拒绝。
// 这是 PKCE 的整个意义：授权码被截获时，没有 verifier 也换不出 token。
func TestOAuthProvider_Token_PKCE_RequiresVerifier(t *testing.T) {
	db := setupTestDB(t)
	p := newTestProvider(t, db)

	client := &model.OAuthClient{
		ClientID: "pkce-client", ClientSecret: testHashedSecret(t),
		Name: "PKCE App", Scopes: "read",
	}
	require.NoError(t, db.Create(client).Error)
	require.NoError(t, db.Create(&model.User{
		ID: "pkce-user", Username: "pkceuser", Email: "pkce@example.com", Role: "user",
	}).Error)

	verifier := "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	// 用生产代码同一条派生规则算 challenge：测试若自己再写一份，
	// 两边分叉时会一起绿（这正是 PKCE 最不该出错的地方）。
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	require.NoError(t, db.Create(&model.OAuthAuthorize{
		Code: "pkce-code", ClientID: "pkce-client", UserID: "pkce-user",
		Scope: "read", CodeChallenge: challenge, CodeChallengeMethod: "S256",
		ExpiresAt: time.Now().Add(10 * time.Minute),
	}).Error)

	app := iris.New()
	app.Post("/token", p.Token)
	e := httptest.New(t, app)

	// 无 verifier：拒绝
	e.POST("/token").
		WithFormField("grant_type", "authorization_code").
		WithFormField("code", "pkce-code").
		WithFormField("client_id", "pkce-client").
		WithFormField("client_secret", "test-client-secret").
		Expect().
		Status(http.StatusBadRequest).
		JSON().Object().
		Value("error").String().IsEqual("invalid_grant")

	// 错误 verifier：拒绝
	e.POST("/token").
		WithFormField("grant_type", "authorization_code").
		WithFormField("code", "pkce-code").
		WithFormField("client_id", "pkce-client").
		WithFormField("client_secret", "test-client-secret").
		WithFormField("code_verifier", "wrong-verifier").
		Expect().
		Status(http.StatusBadRequest).
		JSON().Object().
		Value("error").String().IsEqual("invalid_grant")

	// 正确 verifier：成功（且授权码已被前两次失败保留下来——失败不该烧掉码）
	e.POST("/token").
		WithFormField("grant_type", "authorization_code").
		WithFormField("code", "pkce-code").
		WithFormField("client_id", "pkce-client").
		WithFormField("client_secret", "test-client-secret").
		WithFormField("code_verifier", verifier).
		Expect().
		Status(http.StatusOK).
		JSON().Object().
		Value("token_type").String().IsEqual("Bearer")
}

// 不带 challenge 的既有授权码路径保持可用（R2 的缓解措施：不破坏旧集成）。
func TestOAuthProvider_Token_PKCE_AbsentChallengeStillWorks(t *testing.T) {
	db := setupTestDB(t)
	p := newTestProvider(t, db)

	require.NoError(t, db.Create(&model.OAuthClient{
		ClientID: "legacy-client", ClientSecret: testHashedSecret(t), Name: "Legacy", Scopes: "read",
	}).Error)
	require.NoError(t, db.Create(&model.User{
		ID: "legacy-user", Username: "legacy", Email: "legacy@example.com", Role: "user",
	}).Error)
	require.NoError(t, db.Create(&model.OAuthAuthorize{
		Code: "legacy-code", ClientID: "legacy-client", UserID: "legacy-user",
		Scope: "read", ExpiresAt: time.Now().Add(10 * time.Minute),
	}).Error)

	app := iris.New()
	app.Post("/token", p.Token)
	httptest.New(t, app).POST("/token").
		WithFormField("grant_type", "authorization_code").
		WithFormField("code", "legacy-code").
		WithFormField("client_id", "legacy-client").
		WithFormField("client_secret", "test-client-secret").
		Expect().
		Status(http.StatusOK)
}

// ── 7.3 refresh token ───────────────────────────────────────────────────────

// 授权码兑换返回 refresh；refresh 可续期；旧 refresh 用后即废（轮转）。
func TestOAuthProvider_Token_RefreshRotates(t *testing.T) {
	db := setupTestDB(t)
	p := newTestProvider(t, db)

	require.NoError(t, db.Create(&model.OAuthClient{
		ClientID: "refresh-client", ClientSecret: testHashedSecret(t), Name: "Refresh", Scopes: "read",
	}).Error)
	require.NoError(t, db.Create(&model.User{
		ID: "refresh-user", Username: "refreshuser", Email: "r@example.com", Role: "user",
	}).Error)
	require.NoError(t, db.Create(&model.OAuthAuthorize{
		Code: "refresh-code", ClientID: "refresh-client", UserID: "refresh-user",
		Scope: "read", ExpiresAt: time.Now().Add(10 * time.Minute),
	}).Error)

	app := iris.New()
	app.Post("/token", p.Token)
	e := httptest.New(t, app)

	first := e.POST("/token").
		WithFormField("grant_type", "authorization_code").
		WithFormField("code", "refresh-code").
		WithFormField("client_id", "refresh-client").
		WithFormField("client_secret", "test-client-secret").
		Expect().Status(http.StatusOK).JSON().Object()

	oldRefresh := first.Value("refresh_token").String().Raw()
	require.NotEmpty(t, oldRefresh)

	// 续期成功，并拿到新的 refresh
	second := e.POST("/token").
		WithFormField("grant_type", "refresh_token").
		WithFormField("refresh_token", oldRefresh).
		WithFormField("client_id", "refresh-client").
		WithFormField("client_secret", "test-client-secret").
		Expect().Status(http.StatusOK).JSON().Object()

	newRefresh := second.Value("refresh_token").String().Raw()
	assert.NotEmpty(t, newRefresh)
	assert.NotEqual(t, oldRefresh, newRefresh, "refresh 必须轮转，不能原样返回")

	// 旧 refresh 已作废：重放必须被拒
	e.POST("/token").
		WithFormField("grant_type", "refresh_token").
		WithFormField("refresh_token", oldRefresh).
		WithFormField("client_id", "refresh-client").
		WithFormField("client_secret", "test-client-secret").
		Expect().
		Status(http.StatusBadRequest).
		JSON().Object().
		Value("error").String().IsEqual("invalid_grant")
}

// client_credentials 无用户，不得签发 refresh（否则第三方能无限续期一个无主令牌）。
func TestOAuthProvider_Token_ClientCredentialsHasNoRefresh(t *testing.T) {
	db := setupTestDB(t)
	p := newTestProvider(t, db)

	require.NoError(t, db.Create(&model.OAuthClient{
		ClientID: "cc-client", ClientSecret: testHashedSecret(t), Name: "CC", Scopes: "read",
	}).Error)

	app := iris.New()
	app.Post("/token", p.Token)
	httptest.New(t, app).POST("/token").
		WithFormField("grant_type", "client_credentials").
		WithFormField("client_id", "cc-client").
		WithFormField("client_secret", "test-client-secret").
		WithFormField("scope", "read").
		Expect().
		Status(http.StatusOK).
		JSON().Object().
		NotContainsKey("refresh_token")
}

// ── 7.4 userinfo ────────────────────────────────────────────────────────────

// userinfo 按 scope 收窄：没有 email scope 就不返回 email。
func TestOAuthProvider_Userinfo_ScopeNarrowing(t *testing.T) {
	db := setupTestDB(t)
	p := newTestProvider(t, db)

	require.NoError(t, db.Create(&model.OAuthClient{
		ClientID: "ui-client", ClientSecret: testHashedSecret(t), Name: "UI", Scopes: "read email",
	}).Error)
	require.NoError(t, db.Create(&model.User{
		ID: "ui-user", Username: "uiuser", Email: "ui@example.com", Role: "user", EmailVerified: true,
	}).Error)

	app := iris.New()
	app.Get("/userinfo", p.Userinfo)
	e := httptest.New(t, app)

	// 有 email scope：返回 email + email_verified
	withEmail, _, err := p.issueOAuthAccessToken(context.Background(), "ui-client", "ui-user", "read email", false)
	require.NoError(t, err)
	body := e.GET("/userinfo").
		WithHeader("Authorization", "Bearer "+withEmail).
		Expect().Status(http.StatusOK).JSON().Object()
	body.Value("sub").String().IsEqual("ui-user")
	body.Value("email").String().IsEqual("ui@example.com")
	body.Value("email_verified").Boolean().IsTrue()

	// 无 email scope：不得泄露 email
	noEmail, _, err := p.issueOAuthAccessToken(context.Background(), "ui-client", "ui-user", "read", false)
	require.NoError(t, err)
	e.GET("/userinfo").
		WithHeader("Authorization", "Bearer "+noEmail).
		Expect().Status(http.StatusOK).JSON().Object().
		NotContainsKey("email")
}

// 无 token / 伪造 token 一律 401（userinfo 是受保护端点）。
func TestOAuthProvider_Userinfo_RequiresToken(t *testing.T) {
	db := setupTestDB(t)
	p := newTestProvider(t, db)

	app := iris.New()
	app.Get("/userinfo", p.Userinfo)
	e := httptest.New(t, app)

	e.GET("/userinfo").
		Expect().
		Status(http.StatusUnauthorized).
		JSON().Object().
		Value("error").String().IsEqual("invalid_token")

	e.GET("/userinfo").
		WithHeader("Authorization", "Bearer of_at_forged").
		Expect().
		Status(http.StatusUnauthorized)
}

// ── 7.5 OAuthGrant ──────────────────────────────────────────────────────────

// 已有授权时跳过同意页直接发码；撤销后重新要求同意。
func TestOAuthProvider_Grant_SkipsConsentAndRevokeRestores(t *testing.T) {
	db := setupTestDB(t)
	p := newTestProvider(t, db)

	require.NoError(t, db.Create(&model.OAuthClient{
		ClientID: "grant-client", ClientSecret: testHashedSecret(t),
		Name: "Grant", RedirectURIs: `["https://example.com/cb"]`, Scopes: "read",
	}).Error)

	app := iris.New()
	app.Use(func(ctx iris.Context) {
		ctx.Values().Set("username", "grantuser")
		ctx.Values().Set("user_uuid", "grant-user")
		ctx.Values().Set("user_role", "user")
		ctx.Next()
	})
	app.Get("/authorize", p.Authorize)
	app.Post("/authorize", p.Authorize)

	e := httptest.New(t, app)

	// 先同意一次，建立 grant
	e.POST("/authorize").
		WithRedirectPolicy(httpexpect.DontFollowRedirects).
		WithFormField("response_type", "code").
		WithFormField("client_id", "grant-client").
		WithFormField("redirect_uri", "https://example.com/cb").
		WithFormField("scope", "read").
		WithFormField("approved", "true").
		Expect().Status(http.StatusFound)

	// 已有 grant：GET 直接 302 发码，不再渲染同意页
	e.GET("/authorize").
		WithRedirectPolicy(httpexpect.DontFollowRedirects).
		WithQuery("response_type", "code").
		WithQuery("client_id", "grant-client").
		WithQuery("redirect_uri", "https://example.com/cb").
		WithQuery("scope", "read").
		Expect().Status(http.StatusFound)

	// 撤销后回到同意页
	require.NoError(t, db.Where("user_id = ? AND client_id = ?", "grant-user", "grant-client").
		Delete(&model.OAuthGrant{}).Error)
	e.GET("/authorize").
		WithRedirectPolicy(httpexpect.DontFollowRedirects).
		WithQuery("response_type", "code").
		WithQuery("client_id", "grant-client").
		WithQuery("redirect_uri", "https://example.com/cb").
		WithQuery("scope", "read").
		Expect().Status(http.StatusOK).ContentType("text/html", "utf-8")
}

// iss 必须是 "<scheme>://<host>"，不能是 "http://://host"。
//
// iris 的 ctx.Scheme() 自带 "://"，拼接时多写一次不会编译报错，只会让
// 所有依赖 iss 做比对的一方（OIDC 客户端、discovery 校验）静默拒收。
func TestOAuthProvider_Userinfo_IssuerIsWellFormed(t *testing.T) {
	db := setupTestDB(t)
	p := newTestProvider(t, db)

	require.NoError(t, db.Create(&model.OAuthClient{
		ClientID: "iss-client", ClientSecret: testHashedSecret(t), Name: "Iss", Scopes: "read",
	}).Error)
	require.NoError(t, db.Create(&model.User{
		ID: "iss-user", Username: "issuser", Email: "iss@example.com", Role: "user",
	}).Error)

	token, _, err := p.issueOAuthAccessToken(context.Background(), "iss-client", "iss-user", "read", false)
	require.NoError(t, err)

	app := iris.New()
	app.Get("/userinfo", p.Userinfo)

	body := httptest.New(t, app).GET("/userinfo").
		WithHeader("Authorization", "Bearer "+token).
		Expect().Status(http.StatusOK).JSON().Object()

	// httptest 的请求没有 Host 头，requestIssuer 会返回空串并**省略** iss——
	// 半截 "http://" 比没有更糟，它看起来像合法值。
	body.NotContainsKey("iss")

	// 带 Host 时必须是 scheme://host，且不能出现重复分隔符。
	withHost := httptest.New(t, app).GET("/userinfo").
		WithHeader("Authorization", "Bearer "+token).
		WithHeader("Host", "forum.example.com").
		Expect().Status(http.StatusOK).JSON().Object()
	iss := withHost.Value("iss").String().Raw()
	assert.NotContains(t, iss, "://://", "iss 里不能出现重复的 scheme 分隔符")
	assert.Equal(t, "http://forum.example.com", iss)
}
