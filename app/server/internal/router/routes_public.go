package router

import (
	"time"

	"feedchamber/internal/middleware"
	"feedchamber/internal/model"

	"github.com/kataras/iris/v12"
)

// publicRoutes 无需登录的公开端点：健康检查以外的公共读接口，以及注册/登录、
// OAuth 消费者与自建 OAuth provider 的公开部分、SSO OIDC 的公开部分。
func (r *reg) publicRoutes() {
	v1, h, deps, gw := r.v1, r.h, r.deps, r.gw

	v1.Post("/settings/public", h.Core.Setting.GetPublic)
	v1.Post("/themes/list", h.Ops.Theme.List)
	v1.Post("/leaderboard/list", h.Growth.Leaderboard.List)
	v1.Post("/badges/list", h.Growth.Badge.List)
	v1.Get("/upload/file/{key}", h.Ops.Upload.GetFileByKey)

	// ── 站点自定义层（公开读） ────────────────────────────────
	// 自定义页与前台聚合（导航 / 首页模块 / 生效片段）必须匿名可读：
	// 它们参与首屏注入，登录墙会让人看不到自己配的 CSS。
	v1.Get("/pages/{slug}", h.Ops.Customize.GetPublicPage)
	v1.Post("/customization/public", h.Ops.Customize.GetPublicCustomization)
	v1.Post("/slots/public", h.Ops.Slot.Public)

	v1.PartyFunc("/auth", func(auth iris.Party) {
		auth.Post("/register",
			middleware.RateLimit(deps.Limiter, "register", 5, time.Minute),
			h.Identity.Auth.Register)
		auth.Post("/login",
			middleware.RateLimit(deps.Limiter, "login", 10, time.Minute),
			h.Identity.Auth.Login)
		auth.Post("/forgot_password",
			middleware.RateLimit(deps.Limiter, "forgot_password", 3, time.Minute),
			h.Identity.Auth.ForgotPassword)
		auth.Post("/reset_password_by_code",
			middleware.RateLimit(deps.Limiter, "reset_password_by_code", 5, time.Minute),
			h.Identity.Auth.ResetPasswordByCode)
		auth.Post("/mfa/verify",
			middleware.RateLimit(deps.Limiter, "mfa_verify", 20, time.Minute),
			h.Identity.MFA.VerifyLogin)
	})

	// ── OAuth (public, callback + provider endpoints) ─────────
	v1.PartyFunc("/oauth", func(oauth iris.Party) {
		// Consumer OAuth (external login flow)
		oauth.Get("/providers", h.Identity.OAuth.GetAllProviderConfigs)
		oauth.Get("/{provider}/auth", h.Identity.OAuth.GetAuthURL)
		oauth.Get("/{provider}/callback", h.Identity.OAuth.HandleCallback)
		oauth.Get("/{provider}/config", h.Identity.OAuth.GetProviderConfig)

		// OAuth provider (this server as OAuth 2.0 provider)
		// Token and revoke authenticate the client, not a user
		oauth.Post("/token", gw.Provider.Token)
		oauth.Post("/revoke", gw.Provider.Revoke)
	})

	// -- SSO OIDC (public endpoints) -----------------------------------------
	v1.PartyFunc("/sso", func(sso iris.Party) {
		sso.Post("/token", gw.SSO.Token)
		sso.Get("/userinfo", gw.SSO.UserInfo)
	})
}

// publicOptionalRoutes 公开但可选登录的读端点：可选会话解析已由 v1 层的 gw.Preflight()
// 覆盖，这里只用 AuthGate 按设置项决定是否要求登录。
func (r *reg) publicOptionalRoutes() {
	v1, h, deps := r.v1, r.h, r.deps

	v1.PartyFunc("/tags", func(t iris.Party) {
		t.Post("/list", middleware.AuthGate(deps, model.SettingTagListAuthRequired), h.Content.Tag.List)
	})
	v1.PartyFunc("/spaces", func(s iris.Party) {
		s.Post("/tree", middleware.AuthGate(deps, model.SettingSpaceViewAuthRequired), h.Content.Space.Tree)
		s.Post("/flat", middleware.AuthGate(deps, model.SettingSpaceViewAuthRequired), h.Content.Space.Flat)
		s.Post("/roots", middleware.AuthGate(deps, model.SettingSpaceViewAuthRequired), h.Content.Space.Roots)
		s.Post("/{space_id}/children", middleware.AuthGate(deps, model.SettingSpaceViewAuthRequired), h.Content.Space.Children)
		s.Post("/{space_id}/ancestors", middleware.AuthGate(deps, model.SettingSpaceViewAuthRequired), h.Content.Space.Ancestors)
		s.Post("/{space_id}/breadcrumb", middleware.AuthGate(deps, model.SettingSpaceViewAuthRequired), h.Content.Space.Breadcrumb)
		s.Post("/{space_id}/descendants", middleware.AuthGate(deps, model.SettingSpaceViewAuthRequired), h.Content.Space.Descendants)
		s.Post("/{space_id}/subtree", middleware.AuthGate(deps, model.SettingSpaceViewAuthRequired), h.Content.Space.SubTree)
		s.Post("/{space_id}", middleware.AuthGate(deps, model.SettingSpaceViewAuthRequired), h.Content.Space.Get)
	})
	// 等级名称是公开配置（前端展示用），不含任何管理字段。
	v1.Get("/levels", h.Growth.Trust.GetPublicLevels)
	v1.PartyFunc("/announcements", func(a iris.Party) {
		a.Post("/published", middleware.AuthGate(deps, model.SettingAnnouncementAuthRequired), h.Ops.Announcement.ListPublished)
		a.Get("/{id}", middleware.AuthGate(deps, model.SettingAnnouncementAuthRequired), h.Ops.Announcement.Get)
	})
}
