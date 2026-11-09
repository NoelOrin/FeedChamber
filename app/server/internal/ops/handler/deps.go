package handler

import (
	content "feedchamber/internal/content/service"
	core "feedchamber/internal/core/service"
	engagement "feedchamber/internal/engagement/service"
	growth "feedchamber/internal/growth/service"
	identity "feedchamber/internal/identity/service"
	ops "feedchamber/internal/ops/service"
	"feedchamber/internal/pkg/kvstore"
)

// Deps 是本域 HTTP 层消费的服务，由 composition root（server/wiring.go）从容器填入。
// 显式列出而非传容器：漏接线是编译错误，"本层依赖什么"在一个结构体里可读完。
type Deps struct {
	Admin        ops.AdminService
	Announcement ops.AnnouncementService
	AuditLog     core.AuditLogService
	Backup       ops.BackupService
	Content      content.ContentService
	Customize    ops.CustomizeService
	Follow       engagement.FollowService
	KV           kvstore.Store
	Motion       ops.MotionService
	Plugin       ops.PluginService
	Post         content.PostService
	Setting      core.SettingService
	Slot         ops.SlotService
	Space        content.SpaceService
	Tag          content.TagService
	Theme        ops.ThemeService
	Trust        growth.TrustService
	Upload       ops.UploadService
	User         identity.UserService
	Webhook      ops.WebhookService
}
