package router

import (
	"feedchamber/internal/middleware"
	"feedchamber/internal/model"

	"github.com/kataras/iris/v12"
)

// spaceManageRoutes 版面的写操作（版面树的公开读在 publicOptionalRoutes 里）。
func (r *reg) spaceManageRoutes() {
	protected, h := r.protected, r.h

	// ── Space ─────────────────────────────────────────────────
	protected.PartyFunc("/spaces", func(s iris.Party) {
		s.Post("/create", h.Content.Space.Create)
		s.Post("/reorder", h.Content.Space.Reorder)
		s.Post("/{space_id}/update", h.Content.Space.Update)
		s.Post("/{space_id}/delete", h.Content.Space.Delete)
		s.Post("/{space_id}/status", h.Content.Space.ToggleActive)
		s.Post("/{space_id}/move", h.Content.Space.Move)
	})
}

// adminRoutes 管理后台：邀请、注册审批、公告、设置、禁言列表、备份、插件、回收站、审核、webhook、统计与检索、批量操作、审计日志、
// 计数器对账。
func (r *reg) adminRoutes() {
	protected, h, deps := r.protected, r.h, r.deps

	// ── Admin ─────────────────────────────────────────────────
	protected.PartyFunc("/admin", func(a iris.Party) {
		// ── Invites ────────────────────────────────────────────
		a.PartyFunc("/invites", func(ai iris.Party) {
			ai.Post("/list", h.Identity.Invite.List)
			ai.Post("/create", h.Identity.Invite.Create)
			ai.Post("/{id}/delete", h.Identity.Invite.Delete)
		})

		// ── Registration approval ─────────────────────────────
		a.Post("/users/{id}/approve_registration", h.Identity.Auth.ApproveRegistration)

		// ── Announcements ──────────────────────────────────────
		a.PartyFunc("/announcements", func(aa iris.Party) {
			aa.Post("/list", h.Ops.Announcement.List)
			aa.Post("/create", h.Ops.Announcement.Create)
			aa.Post("/{id}/update", h.Ops.Announcement.Update)
			aa.Post("/{id}/delete", h.Ops.Announcement.Delete)
			aa.Post("/{id}/publish", h.Ops.Announcement.Publish)
			aa.Post("/{id}/unpublish", h.Ops.Announcement.Unpublish)
		})

		// ── Settings ──────────────────────────────────────────
		a.PartyFunc("/settings", func(as iris.Party) {
			as.Post("", h.Core.Setting.GetAll)
			as.Post("/batch", h.Core.Setting.BatchSet)
			// 邮件自测：固定串挂在 /{key} 之前，避免 "email" 被当成设置键。
			as.Post("/email/test", h.Core.Setting.SendEmailTest)
			as.Post("/{key}", h.Core.Setting.Get)
			as.Post("/{key}/update", h.Core.Setting.Set)
			as.Post("/{key}/delete", h.Core.Setting.Delete)
		})

		// ── Banned ────────────────────────────────────────────
		a.Post("/banned/list", h.Identity.Banned.List)

		// ── Backups ────────────────────────────────────────────
		a.PartyFunc("/backups", func(b iris.Party) {
			b.Use(middleware.RequirePermission(deps, model.PermBackupManage))
			b.Post("/create", h.Ops.Backup.Create)
			b.Post("/list", h.Ops.Backup.List)
			b.Post("/cleanup", h.Ops.Backup.Cleanup)
			b.Post("/{id}/download", h.Ops.Backup.Download)
			b.Post("/{id}/restore", h.Ops.Backup.Restore)
			b.Post("/{id}/delete", h.Ops.Backup.Delete)
		})

		// ── Plugins ────────────────────────────────────────────
		//
		// 读接口挂 plugin:read，写接口挂 plugin:manage。
		// 网关的 path→permission 映射把 /api/v1/admin/plugins/ 整体挂在
		// plugin:manage 前缀上，这里的读路由另加 plugin:read 做双保险——
		// 「只想看看装了哪些插件」的 Key 不该顺手拿到安装/卸载能力。
		//
		// 固定段 /sources/* 排在参数段 /{id}/* 之前：Iris 虽按静态段优先
		// 匹配，但沿本文件既有约定（固定路径必须先注册）以防将来换路由库。
		a.PartyFunc("/plugins", func(p iris.Party) {
			p.Post("/list", middleware.RequirePermission(deps, model.PermPluginRead), h.Ops.Plugin.List)
			p.Post("/sources/list", middleware.RequirePermission(deps, model.PermPluginRead), h.Ops.Plugin.ListSources)
			p.Post("/installs/list", middleware.RequirePermission(deps, model.PermPluginRead), h.Ops.Plugin.ListInstalls)
			p.Post("/preview", middleware.RequirePermission(deps, model.PermPluginManage), h.Ops.Plugin.Preview)
			p.Post("/install", middleware.RequirePermission(deps, model.PermPluginManage), h.Ops.Plugin.Install)
			p.Post("/sources/create", middleware.RequirePermission(deps, model.PermPluginManage), h.Ops.Plugin.CreateSource)
			p.Post("/sources/{id}/approve", middleware.RequirePermission(deps, model.PermPluginManage), h.Ops.Plugin.ApproveSource)
			p.Post("/sources/{id}/reject", middleware.RequirePermission(deps, model.PermPluginManage), h.Ops.Plugin.RejectSource)
			p.Post("/{id}/update", middleware.RequirePermission(deps, model.PermPluginManage), h.Ops.Plugin.Update)
			// 启停是写操作：只读凭证不得停掉全站插件。
			p.Post("/{id}/status", middleware.RequirePermission(deps, model.PermPluginManage), h.Ops.Plugin.SetEnabled)
			p.Post("/{id}/uninstall", middleware.RequirePermission(deps, model.PermPluginManage), h.Ops.Plugin.Uninstall)
			p.Post("/versions/list", middleware.RequirePermission(deps, model.PermPluginRead), h.Ops.Plugin.ListVersions)
			p.Post("/{id}/rollback", middleware.RequirePermission(deps, model.PermPluginManage), h.Ops.Plugin.Rollback)
			p.Post("/{id}/delete", middleware.RequirePermission(deps, model.PermPluginManage), h.Ops.Plugin.Delete)
		})

		// ── Slots（壳层插槽）─────────────────────────────────────
		// 插槽属于站点自定义层，复用 customize 的读写权限码，不新造。
		a.PartyFunc("/slots", func(sl iris.Party) {
			sl.Use(middleware.RequirePermission(deps, model.PermCustomizeRead))
			sl.Post("/list", h.Ops.Slot.List)
		})
		a.PartyFunc("/slots", func(sl iris.Party) {
			sl.Use(middleware.RequirePermission(deps, model.PermCustomizeWrite))
			sl.Post("/create", h.Ops.Slot.Create)
			sl.Post("/{id}/update", h.Ops.Slot.Update)
			sl.Post("/{id}/delete", h.Ops.Slot.Delete)
		})

		// ── Trash / Restore ────────────────────────────────────
		a.PartyFunc("/trash", func(t iris.Party) {
			t.Post("/posts/list", h.Ops.Trash.ListPosts)
			t.Post("/posts/{id}/restore", h.Ops.Trash.RestorePost)
			t.Post("/comments/list", h.Ops.Trash.ListComments)
			t.Post("/comments/{id}/restore", h.Ops.Trash.RestoreComment)
		})

		// ── Moderation ────────────────────────────────────────
		a.PartyFunc("/moderation", func(am iris.Party) {
			am.Post("/pending", h.Content.Moderation.ListPending)
			am.Post("/{id}/approve", h.Content.Moderation.Approve)
			am.Post("/{id}/reject", h.Content.Moderation.Reject)
			am.Post("/rules/create", h.Content.Moderation.CreateRule)
			am.Post("/rules/update", h.Content.Moderation.UpdateRule)
			am.Post("/rules/delete", h.Content.Moderation.DeleteRule)
			am.Post("/rules/list", h.Content.Moderation.ListRules)
			am.Post("/configs", h.Content.Moderation.GetConfigs)
			am.Post("/configs/set", h.Content.Moderation.SetConfig)
		})

		// ── Webhooks ──────────────────────────────────────────
		a.PartyFunc("/webhooks", func(w iris.Party) {
			w.Use(middleware.RequirePermission(deps, model.PermRoleManage))
			w.Post("/create", h.Ops.Webhook.Create)
			w.Post("/list", h.Ops.Webhook.List)
			w.Post("/{id}/update", h.Ops.Webhook.Update)
			w.Post("/{id}/delete", h.Ops.Webhook.Delete)
			w.Post("/{id}/deliveries/list", h.Ops.Webhook.ListDeliveries)
			w.Post("/{id}/ping", h.Ops.Webhook.Ping)
			w.Post("/{id}/deliveries/{deliveryId}/retry", h.Ops.Webhook.RetryDelivery)
		})

		// ── Site Customization（站点自定义层，P1） ─────────────
		// 读用 customize:read，写用 customize:write。发布用 customize:publish。
		a.PartyFunc("/customization", func(ac iris.Party) {
			// 片段
			ac.Post("/snippets/list", h.Ops.Customize.ListSnippets)
			ac.Post("/snippets/create", h.Ops.Customize.CreateSnippet)
			ac.Post("/snippets/{id}/update", h.Ops.Customize.UpdateSnippet)
			ac.Post("/snippets/{id}/delete", h.Ops.Customize.DeleteSnippet)
			// 启用 JS/HTML 片段 = 让任意脚本对全站访客生效，风险级别等同于发布：
			// 单独要求 customize:publish，不能与「改配置」共用 customize:write。
			ac.Post("/snippets/{id}/toggle",
				middleware.RequirePermission(deps, model.PermCustomizePublish),
				h.Ops.Customize.ToggleSnippet)
			// 主题 token
			ac.Post("/tokens/list", h.Ops.Customize.ListThemeTokens)
			ac.Post("/tokens/set", h.Ops.Customize.SetThemeTokens)
			ac.Post("/tokens/clear", h.Ops.Customize.ClearThemeTokens)
			ac.Post("/tokens/{token}/delete", h.Ops.Customize.DeleteThemeToken)
			// 导航
			ac.Post("/nav/list", h.Ops.Customize.ListNavItems)
			ac.Post("/nav/create", h.Ops.Customize.CreateNavItem)
			ac.Post("/nav/{id}/update", h.Ops.Customize.UpdateNavItem)
			ac.Post("/nav/{id}/delete", h.Ops.Customize.DeleteNavItem)
			// 首页模块
			ac.Post("/modules/list", h.Ops.Customize.ListHomeModules)
			ac.Post("/modules/create", h.Ops.Customize.CreateHomeModule)
			ac.Post("/modules/{id}/update", h.Ops.Customize.UpdateHomeModule)
			ac.Post("/modules/{id}/delete", h.Ops.Customize.DeleteHomeModule)
			// 自定义页
			ac.Post("/pages/list", h.Ops.Customize.ListCustomPages)
			ac.Post("/pages/create", h.Ops.Customize.CreateCustomPage)
			ac.Post("/pages/{id}/update", h.Ops.Customize.UpdateCustomPage)
			ac.Post("/pages/{id}/delete", h.Ops.Customize.DeleteCustomPage)
			// 发布自定义页同样可能把草稿里的 HTML 直接推到前台，按 publish 门控。
			ac.Post("/pages/{id}/publish",
				middleware.RequirePermission(deps, model.PermCustomizePublish),
				h.Ops.Customize.PublishCustomPage)
		})

		// ── 本站 MCP Server 工具管理（P2） ─────────────────────
		a.PartyFunc("/mcp", func(am iris.Party) {
			am.Use(middleware.RequirePermission(deps, model.PermSettingManage))
			am.Post("/tools", h.Core.MCPServer.ListTools)
			am.Post("/tools/status", h.Core.MCPServer.SetToolEnabled)
		})

		// ── External MCP Servers（P3） ─────────────────────────
		a.PartyFunc("/mcp-servers", func(am iris.Party) {
			am.Use(middleware.RequirePermission(deps, model.PermSettingManage))
			am.Post("/list", h.Core.MCPServer.List)
			am.Post("/create", h.Core.MCPServer.Create)
			am.Post("/{id}/update", h.Core.MCPServer.Update)
			am.Post("/{id}/delete", h.Core.MCPServer.Delete)
			am.Post("/{id}/test", h.Core.MCPServer.Test)
		})

		// ── Stats / Dashboard ─────────────────────────────────
		a.Post("/stats", h.Ops.Admin.GetStats)
		a.Post("/dashboard", h.Ops.Admin.Dashboard)

		// ── Search & User Activities ──────────────────────────
		a.Post("/search", h.Ops.Admin.Search)
		a.Post("/user/{id}/activities", h.Ops.Admin.GetUserActivities)

		// ── Batch Operations ──────────────────────────────────
		a.PartyFunc("/batch", func(ab iris.Party) {
			ab.Post("/users", h.Ops.Admin.BatchUsers)
			ab.Post("/posts", h.Ops.Admin.BatchPosts)
			ab.Post("/comments", h.Ops.Admin.BatchComments)
		})

		// ── Audit Logs ────────────────────────────────────────
		a.Post("/audit_logs/list", h.Ops.Admin.ListAuditLogs)

		// ── Reconcile ─────────────────────────────────────────
		a.Post("/reconcile/counters", h.Ops.Admin.ReconcileCounters)
	})
}
