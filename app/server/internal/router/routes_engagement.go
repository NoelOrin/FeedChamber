package router

import (
	"github.com/kataras/iris/v12"
)

// engagementRoutes 用户互动：收藏列表、评论管理端读删与版本、点赞与回复、帖子订阅、关注与拉黑。
func (r *reg) engagementRoutes() {
	protected, h := r.protected, r.h

	// ── Favorites list ────────────────────────────────────────
	protected.PartyFunc("/favorites", func(f iris.Party) {
		f.Post("/list", h.Engagement.Favorite.ListByUser)
	})

	// ── Comments (admin delete only) ────────────────────────────
	protected.PartyFunc("/comments", func(c iris.Party) {
		c.Get("/{id}", h.Content.Content.AdminGet)
		c.Post("/{id}/delete", h.Content.Content.AdminDelete)
		c.Post("/{id}/revisions/list", h.Content.Revision.ListComment)
		c.Post("/{id}/revisions/{revisionId}/restore", h.Content.Revision.RestoreComment)
	})

	// ── Content standalone ────────────────────────────────────
	protected.PartyFunc("/contents/{contentId}", func(c iris.Party) {
		c.Post("/like", h.Engagement.Like.ToggleContentLike)
		c.Post("/like/status", h.Engagement.Like.GetContentLikeStatus)
		c.Post("/replies", h.Content.Content.ListReplies)
	})

	// ── Watches ───────────────────────────────────────────────
	protected.PartyFunc("/watches", func(w iris.Party) {
		w.Post("/set", h.Engagement.Watch.Set)
		w.Post("/list", h.Engagement.Watch.List)
		w.Post("/delete", h.Engagement.Watch.Delete)
		w.Post("/status", h.Engagement.Watch.GetStatus)
	})

	// ── Follow ────────────────────────────────────────────────
	protected.PartyFunc("/users/{userId}", func(u iris.Party) {
		u.Post("/follow", h.Engagement.Follow.Follow)
		u.Post("/unfollow", h.Engagement.Follow.Unfollow)
		u.Post("/follow/status", h.Engagement.Follow.GetStatus)
		u.Post("/followers", h.Engagement.Follow.GetFollowers)
		u.Post("/following", h.Engagement.Follow.GetFollowing)
		u.Post("/counts", h.Engagement.Follow.GetCounts)
		u.Post("/block", h.Engagement.UserBlock.Block)
		u.Post("/unblock", h.Engagement.UserBlock.Unblock)
		u.Post("/block/status", h.Engagement.UserBlock.Status)
	})

	protected.PartyFunc("/blocks", func(b iris.Party) {
		b.Post("/list", h.Engagement.UserBlock.List)
	})
}

// uploadRoutes 文件上传与预签名（按 key 公开读取在 publicRoutes 里）。
func (r *reg) uploadRoutes() {
	protected, h := r.protected, r.h

	// ── Upload ────────────────────────────────────────────────
	protected.PartyFunc("/upload", func(u iris.Party) {
		u.Post("", h.Ops.Upload.Upload)
		u.Post("/presign", h.Ops.Upload.Presign)
		u.Post("/confirm", h.Ops.Upload.Confirm)
		u.Post("/list", h.Ops.Upload.List)
		u.Get("/{id}", h.Ops.Upload.GetFile)
		u.Post("/{id}/delete", h.Ops.Upload.Delete)
	})
}
