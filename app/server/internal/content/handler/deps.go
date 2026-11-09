package handler

import (
	content "feedchamber/internal/content/service"
	core "feedchamber/internal/core/service"
	growth "feedchamber/internal/growth/service"
)

// Deps 是本域 HTTP 层消费的服务，由 composition root（server/wiring.go）从容器填入。
// 显式列出而非传容器：漏接线是编译错误，"本层依赖什么"在一个结构体里可读完。
type Deps struct {
	AuditLog   core.AuditLogService
	Content    content.ContentService
	Draft      content.DraftService
	Moderation content.ModerationService
	Post       content.PostService
	Revision   content.RevisionService
	Space      content.SpaceService
	Tag        content.TagService
	Trust      growth.TrustService
}
