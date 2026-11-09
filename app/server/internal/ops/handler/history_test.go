package handler

import (
	"context"
	"testing"

	content "feedchamber/internal/content/service"
	"feedchamber/internal/model"
	"feedchamber/internal/pkg"

	"github.com/kataras/iris/v12"
	"github.com/kataras/iris/v12/httptest"
	"github.com/stretchr/testify/require"
)

// stubHistoryService 只实现本用例关心的四个出口，其余由嵌入的 nil 接口占位。
// handler 层只验参数解析、ctx 身份注入与统一信封，业务判定在 service 层的
// history_test.go（真实 sqlite）里。
type stubHistoryService struct {
	content.PostService
	listPage      int
	listPageSize  int
	viewPostID    string
	viewCursor    string
	deletedPostID string
	cleared       bool
	viewErr       error
}

func (s *stubHistoryService) ListHistory(_ context.Context, page, pageSize int) ([]model.PostListItem, int, error) {
	s.listPage, s.listPageSize = page, pageSize
	return []model.PostListItem{{ID: "p1", LastContentID: "c-9", LastViewedAt: nil}}, 1, nil
}

func (s *stubHistoryService) RecordView(_ context.Context, postID, lastContentID string) error {
	s.viewPostID, s.viewCursor = postID, lastContentID
	return s.viewErr
}

func (s *stubHistoryService) DeleteHistory(_ context.Context, postID string) error {
	s.deletedPostID = postID
	return nil
}

func (s *stubHistoryService) ClearHistory(_ context.Context) error {
	s.cleared = true
	return nil
}

// historyTestApp 复刻网关在 protected 路由上做的事：把会话身份写进 ctx values，
// 再挂上被测 handler。不挂 Enforce 是因为本用例测的是 handler 本身。
func historyTestApp(svc content.PostService) *iris.Application {
	app := iris.New()
	h := newHistoryHandler(svc)
	app.Use(func(ctx iris.Context) {
		ctx.Values().Set(pkg.CtxUserID, "u-1")
		ctx.Values().Set(pkg.CtxRole, "user")
		ctx.Next()
	})
	app.Post("/api/v1/history/list", h.List)
	app.Post("/api/v1/history/clear", h.Clear)
	app.Post("/api/v1/history/{postId}/delete", h.Delete)
	return app
}

// 列表：空 body 是合法请求（默认分页），不能打成 400。
// 这条是仓库里反复踩的坑：ctx.ReadJSON 在无 body 时返回 io.EOF。
func TestHistoryHandler_List_EmptyBodyUsesDefaultPagination(t *testing.T) {
	svc := &stubHistoryService{}
	e := httptest.New(t, historyTestApp(svc))

	resp := e.POST("/api/v1/history/list").Expect().Status(200).JSON().Object()
	resp.Value("code").Number().IsEqual(0)
	resp.Value("msg").String().IsEqual("success")
	require.Equal(t, 1, svc.listPage)
	require.Equal(t, pkg.PageDefaultSize, svc.listPageSize)
}

// 网络分页字段是 page / page_size（2026-11-11 全站统一的唯一规范名）。
func TestHistoryHandler_List_BodyCarriesPageAndPageSize(t *testing.T) {
	svc := &stubHistoryService{}
	e := httptest.New(t, historyTestApp(svc))

	e.POST("/api/v1/history/list").WithJSON(iris.Map{"page": 3, "page_size": 7}).
		Expect().Status(200)
	require.Equal(t, 3, svc.listPage)
	require.Equal(t, 7, svc.listPageSize)
}

// 旧的驼峰 pageSize 不再被接受：硬切后必须显式钉住，避免有人「顺手兼容」
// 又把它加回来，让两个名字重新并存。
func TestHistoryHandler_List_LegacyCamelCaseIgnored(t *testing.T) {
	svc := &stubHistoryService{}
	e := httptest.New(t, historyTestApp(svc))

	e.POST("/api/v1/history/list").WithJSON(iris.Map{"page": 2, "pageSize": 7}).
		Expect().Status(200)
	require.Equal(t, 2, svc.listPage)
	require.Equal(t, pkg.PageDefaultSize, svc.listPageSize,
		"pageSize（驼峰）应被忽略，回退到默认分页")
}

// 列表响应必须带 total，且字段从 model.PostListItem 里透出续读游标。
func TestHistoryHandler_List_ReturnsCursorAndTotal(t *testing.T) {
	svc := &stubHistoryService{}
	e := httptest.New(t, historyTestApp(svc))

	resp := e.POST("/api/v1/history/list").WithJSON(iris.Map{}).Expect().Status(200).JSON().Object()
	data := resp.Value("data").Object()
	data.Value("total").Number().IsEqual(1)
	items := data.Value("items").Array()
	items.Length().IsEqual(1)
	items.Element(0).Object().Value("last_content_id").String().IsEqual("c-9")
}

func TestHistoryHandler_Delete_UsesPathParam(t *testing.T) {
	svc := &stubHistoryService{}
	e := httptest.New(t, historyTestApp(svc))

	e.POST("/api/v1/history/p-42/delete").Expect().Status(200).JSON().Object().
		Value("code").Number().IsEqual(0)
	require.Equal(t, "p-42", svc.deletedPostID)
}

func TestHistoryHandler_Clear_SuccessEnvelope(t *testing.T) {
	svc := &stubHistoryService{}
	e := httptest.New(t, historyTestApp(svc))

	e.POST("/api/v1/history/clear").Expect().Status(200).JSON().Object().
		Value("code").Number().IsEqual(0)
	require.True(t, svc.cleared)
}
