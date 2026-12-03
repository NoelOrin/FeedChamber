package router

import (
	"time"

	"feedchamber/internal/middleware"
	"feedchamber/internal/model"

	"github.com/kataras/iris/v12"
)

// tagManageRoutes 标签的写操作（标签列表在 publicOptionalRoutes 里）。
func (r *reg) tagManageRoutes() {
	protected, h := r.protected, r.h

	// ── Tag ───────────────────────────────────────────────────
	protected.PartyFunc("/tags", func(t iris.Party) {
		t.Post("/create", h.Content.Tag.Create)
		t.Post("/{id}/update", h.Content.Tag.Update)
		t.Post("/{id}/delete", h.Content.Tag.Delete)
	})
}

// postRoutes 帖子与评论：列表/搜索/详情/评论列表走 v1 + 可选登录门控，写操作与置顶、加锁、版本、收藏、
// 管理端评论列表走 protected。
func (r *reg) postRoutes() {
	v1, protected, h, deps := r.v1, r.protected, r.h, r.deps

	// ── Post ──────────────────────────────────────────────────
	// list/search/get are public by default; gates enforce auth when setting is enabled
	v1.PartyFunc("/posts", func(p iris.Party) {
		p.Post("/list", middleware.AuthGate(deps, model.SettingPostAuthRequired), h.Content.Post.List)
		p.Post("/search", middleware.AuthGate(deps, model.SettingPostAuthRequired), h.Content.Post.Search)
		p.Get("/{id}", middleware.AuthGate(deps, model.SettingPostAuthRequired), h.Content.Post.GetByID)
		p.Get("/{id}/detail", middleware.AuthGate(deps, model.SettingPostAuthRequired), h.Content.Post.GetDetail)
		p.Post("/{id}/suggestions", h.Content.Post.Suggestions)

		p.Post("/{postId}/contents/list", middleware.AuthGate(deps, model.SettingCommentAuthRequired), h.Content.Content.ListByPost)
		p.Post("/{postId}/tags", h.Content.Tag.GetPostTags)
	})

	protected.PartyFunc("/posts", func(p iris.Party) {
		p.Post("/batch", h.Content.Post.ListByIDs)
		p.Post("/create", middleware.RateLimit(deps.Limiter, "post_create", 10, time.Minute), h.Content.Post.Create)
		p.Post("/{id}/update", h.Content.Post.Update)
		p.Post("/{id}/delete", h.Content.Post.Delete)
		p.Post("/{id}/pin", h.Content.Post.TogglePin)
		p.Post("/{id}/lock", h.Content.Post.ToggleLock)
		p.Post("/{id}/close", h.Content.Post.SetClosed)
		// 状态直改（审核 / 救回无审核记录的存量待审帖）；网关映射到 report:manage
		p.Post("/{id}/status", h.Content.Post.SetStatus)
		// 设为/取消精华（后台帖子管理）；网关映射到 report:manage
		p.Post("/{id}/feature", h.Content.Post.SetFeatured)
		p.Post("/{id}/read", h.Content.Post.MarkRead)
		// 阅读位置上报（浏览记录 + 评论级续读游标）；与 /read 分途，只写浏览时间
		// 与游标，不写已读标记。身份由会话决定，路径里不带 user id。
		p.Post("/{id}/view", h.Content.Post.RecordView)
		p.Post("/{id}/pin/set", h.Content.Post.SetPin)
		p.Post("/{id}/pin/remove", h.Content.Post.Unpin)
		p.Post("/{id}/revisions/list", h.Content.Revision.ListPost)
		p.Post("/{id}/revisions/{revisionId}/restore", h.Content.Revision.RestorePost)

		p.Post("/{postId}/tags/set", h.Content.Tag.SetPostTags)

		p.Post("/{postId}/contents/create", middleware.RateLimit(deps.Limiter, "comment_create", 30, time.Minute), h.Content.Content.Create)
		p.Post("/{postId}/contents/{id}/update", h.Content.Content.Update)
		p.Post("/{postId}/contents/{id}/delete", h.Content.Content.Delete)

		p.Post("/{postId}/favorite", h.Engagement.Favorite.Toggle)
		p.Post("/{postId}/favorite/status", h.Engagement.Favorite.GetStatus)

		// admin: global comment list
		p.Post("/comments/list", h.Content.Content.ListAll)
	})

	// ── Pinned posts list ────────────────────────────────────
	protected.Post("/posts/pinned/list", h.Content.Post.ListPinned)
}
