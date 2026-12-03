package router

import (
	"time"

	"feedchamber/internal/middleware"

	"github.com/kataras/iris/v12"
)

// messageRoutes 站内消息：私信会话与消息、通知列表与已读、通用 SSE 实时流。
func (r *reg) messageRoutes() {
	protected, h, deps := r.protected, r.h, r.deps

	// ── Notification ──────────────────────────────────────────

	// ── Private messages ─────────────────────────────────────
	protected.PartyFunc("/messages", func(m iris.Party) {
		m.Post("/conversations/list", h.Engagement.PM.ListConversations)
		m.Post("/conversations/create", middleware.RateLimit(deps.Limiter, "pm_conversation_create", 20, time.Minute), h.Engagement.PM.CreateConversation)
		m.Post("/conversations/{id}/messages/list", h.Engagement.PM.ListMessages)
		m.Post("/conversations/{id}/messages/create", middleware.RateLimit(deps.Limiter, "pm_message_create", 60, time.Minute), h.Engagement.PM.SendMessage)
		m.Post("/conversations/{id}/read", h.Engagement.PM.MarkRead)
	})

	protected.PartyFunc("/notifications", func(n iris.Party) {
		n.Post("/list", h.Engagement.Notification.List)
		n.Post("/unread_count", h.Engagement.Notification.CountUnread)
		n.Post("/{id}/read", h.Engagement.Notification.MarkRead)
		n.Post("/read_all", h.Engagement.Notification.MarkAllRead)
		n.Post("/{id}/delete", h.Engagement.Notification.Delete)
		n.Post("/stream", h.Engagement.Notification.Stream)
	})

	// ── Realtime generic SSE ─────────────────────────────────
	protected.Post("/realtime/stream", h.Ops.Realtime.Stream)
}

// reportRoutes 举报。
func (r *reg) reportRoutes() {
	protected, h, deps := r.protected, r.h, r.deps

	// ── Report ────────────────────────────────────────────────
	protected.PartyFunc("/reports", func(r iris.Party) {
		r.Post("/create", middleware.RateLimit(deps.Limiter, "report_create", 10, time.Minute), h.Engagement.Report.Create)
		r.Post("/list", h.Engagement.Report.List)
		r.Get("/{id}", h.Engagement.Report.Get)
		r.Post("/{id}/status", h.Engagement.Report.UpdateStatus)
		r.Post("/{id}/delete", h.Engagement.Report.Delete)
	})
}
