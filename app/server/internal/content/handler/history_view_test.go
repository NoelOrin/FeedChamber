package handler

import (
	"context"
	"testing"

	content "feedchamber/internal/content/service"
	"feedchamber/internal/pkg"

	"github.com/kataras/iris/v12"
	"github.com/kataras/iris/v12/httptest"
	"github.com/stretchr/testify/require"
)

// 本文件是「上报阅读位置」出口（POST /posts/{id}/view）的 handler 契约测试。
// 它原本和浏览记录一起放在 ops 域，但那两个端点分属两个域：
// /history/* 读的是用户中心（ops），/posts/{id}/view 写的是帖子读取面（content）。

// stubPostViewService 只实现本用例关心的方法，其余由嵌入的 nil 接口占位。
type stubPostViewService struct {
	content.PostService
	viewPostID string
	viewCursor string
	viewErr    error
}

func (s *stubPostViewService) RecordView(_ context.Context, postID, lastContentID string) error {
	s.viewPostID = postID
	s.viewCursor = lastContentID
	return s.viewErr
}

func postViewTestApp(svc content.PostService) *iris.Application {
	app := iris.New()
	ph := newPostHandler(svc)
	app.Use(func(ctx iris.Context) {
		ctx.Values().Set(pkg.CtxUserID, "u-1")
		ctx.Values().Set(pkg.CtxRole, "user")
		ctx.Next()
	})
	app.Post("/api/v1/posts/{id}/view", ph.RecordView)
	return app
}

// 上报阅读位置：body 里的 last_content_id 必须原样透传到 service，
// 空 body 也不能打成 400（前端只在滚动后才带游标）。
func TestPostHandler_RecordView_ForwardsCursorAndToleratesEmptyBody(t *testing.T) {
	svc := &stubPostViewService{}
	e := httptest.New(t, postViewTestApp(svc))

	e.POST("/api/v1/posts/p1/view").WithJSON(iris.Map{"last_content_id": "c-12"}).
		Expect().Status(200).JSON().Object().Value("code").Number().IsEqual(0)
	require.Equal(t, "p1", svc.viewPostID)
	require.Equal(t, "c-12", svc.viewCursor)

	e.POST("/api/v1/posts/p1/view").Expect().Status(200)
	require.Equal(t, "", svc.viewCursor)
}

// service 的业务错误必须经 HandleError 变成对应业务码，不能被吞成 200。
func TestPostHandler_RecordView_PropagatesServiceError(t *testing.T) {
	svc := &stubPostViewService{viewErr: pkg.NewAppError(pkg.NOT_FOUND, "评论不存在")}
	e := httptest.New(t, postViewTestApp(svc))

	e.POST("/api/v1/posts/p1/view").WithJSON(iris.Map{"last_content_id": "bogus"}).
		Expect().Status(404).JSON().Object().
		Value("code").Number().IsEqual(int64(pkg.NOT_FOUND))
}
