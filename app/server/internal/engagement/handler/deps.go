package handler

import (
	core "feedchamber/internal/core/service"
	engagement "feedchamber/internal/engagement/service"
	"feedchamber/internal/pkg/kvstore"
)

// Deps 是本域 HTTP 层消费的服务，由 composition root（server/wiring.go）从容器填入。
// 显式列出而非传容器：漏接线是编译错误，"本层依赖什么"在一个结构体里可读完。
type Deps struct {
	AuditLog     core.AuditLogService
	Favorite     engagement.FavoriteService
	Follow       engagement.FollowService
	KV           kvstore.Store
	Like         engagement.LikeService
	Notification engagement.NotificationService
	PM           engagement.PMService
	Report       engagement.ReportService
	Setting      core.SettingService
	UserBlock    engagement.UserBlockService
	Watch        engagement.WatchService
}
