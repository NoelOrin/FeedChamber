package server

import (
	shared "feedchamber/internal/app/handler"
	"feedchamber/internal/container"
	content "feedchamber/internal/content/handler"
	core "feedchamber/internal/core/handler"
	engagement "feedchamber/internal/engagement/handler"
	growth "feedchamber/internal/growth/handler"
	identity "feedchamber/internal/identity/handler"
	ops "feedchamber/internal/ops/handler"
)

// newHandler maps the assembled container onto the HTTP layer's dependency
// lists and assembles every domain's handler aggregate.
//
// It lives in the composition root — not in the container and not in the
// handler packages — so neither side has to know about the other. The mapping
// is grouped by domain: "what does this domain's HTTP layer consume" is
// answerable by reading one block below, and a missing line is still a
// compile error.
func newHandler(c *container.Container) *shared.Handler {
	return shared.New(&shared.Deps{
		MCP: c.MCP.Handler,

		Core: core.Deps{
			AuditLog:   c.AuditLogSvc,
			MCPServer:  c.MCPServerSvc,
			Permission: c.PermissionSvc,
			Setting:    c.SettingSvc,
		},
		Identity: identity.Deps{
			AuditLog:   c.AuditLogSvc,
			Auth:       c.AuthSvc,
			Banned:     c.BannedSvc,
			Email:      c.EmailSvc,
			Group:      c.GroupSvc,
			Invite:     c.InviteSvc,
			MFA:        c.MFASvc,
			OAuth:      c.OAuthSvc,
			Permission: c.PermissionSvc,
			Role:       c.RoleSvc,
			Sessions:   c.SessionSvc,
			Setting:    c.SettingSvc,
			User:       c.UserSvc,
		},
		Growth: growth.Deps{
			AuditLog:    c.AuditLogSvc,
			Badge:       c.BadgeSvc,
			CheckIn:     c.CheckInSvc,
			Gate:        c.GateSvc,
			Leaderboard: c.LeaderboardSvc,
			Trust:       c.TrustSvc,
		},
		Engagement: engagement.Deps{
			AuditLog:     c.AuditLogSvc,
			Favorite:     c.FavoriteSvc,
			Follow:       c.FollowSvc,
			KV:           c.KV,
			Like:         c.LikeSvc,
			Notification: c.NotificationSvc,
			PM:           c.PMSvc,
			Report:       c.ReportSvc,
			Setting:      c.SettingSvc,
			UserBlock:    c.UserBlockSvc,
			Watch:        c.WatchSvc,
		},
		Content: content.Deps{
			AuditLog:   c.AuditLogSvc,
			Content:    c.ContentSvc,
			Draft:      c.DraftSvc,
			Moderation: c.ModerationSvc,
			Post:       c.PostSvc,
			Revision:   c.RevisionSvc,
			Space:      c.SpaceSvc,
			Tag:        c.TagSvc,
			Trust:      c.TrustSvc,
		},
		Ops: ops.Deps{
			Admin:        c.AdminSvc,
			Announcement: c.AnnouncementSvc,
			AuditLog:     c.AuditLogSvc,
			Backup:       c.BackupSvc,
			Content:      c.ContentSvc,
			Customize:    c.CustomizeSvc,
			Follow:       c.FollowSvc,
			KV:           c.KV,
			Motion:       c.MotionSvc,
			Plugin:       c.PluginSvc,
			Post:         c.PostSvc,
			Setting:      c.SettingSvc,
			Slot:         c.SlotSvc,
			Space:        c.SpaceSvc,
			Tag:          c.TagSvc,
			Theme:        c.ThemeSvc,
			Trust:        c.TrustSvc,
			Upload:       c.UploadSvc,
			User:         c.UserSvc,
			Webhook:      c.WebhookSvc,
		},

		Health: shared.HealthDeps{
			Store: c.Store,
			KV:    c.KV,
			Cfg:   c.Config,
		},
	})
}
