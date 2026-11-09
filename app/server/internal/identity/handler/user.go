package handler

import (
	core "feedchamber/internal/core/service"
	identity "feedchamber/internal/identity/service"
	"feedchamber/internal/pkg/httpx"
	"time"

	"feedchamber/internal/model"
	"feedchamber/internal/pkg"

	"github.com/kataras/iris/v12"
)

type UserHandler interface {
	GetProfile(ctx iris.Context)
	GetByID(ctx iris.Context)
	List(ctx iris.Context)
	Search(ctx iris.Context)
	UpdateProfile(ctx iris.Context)
	UpdateRole(ctx iris.Context)
	Delete(ctx iris.Context)
	GetActivity(ctx iris.Context)
}

type userHandler struct {
	svc   identity.UserService
	audit core.AuditLogService
}

func newUserHandler(svc identity.UserService, audit core.AuditLogService) UserHandler {
	return &userHandler{svc: svc, audit: audit}
}

func toUserResponses(users []model.User) []model.UserResponse {
	result := make([]model.UserResponse, len(users))
	for i, u := range users {
		result[i] = u.ToResponse()
	}
	return result
}

// GetProfile 获取当前用户信息
// @Summary      获取当前用户信息
// @Description  获取当前登录用户的详细信息
// @Tags         用户
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Success      200  {object}  pkg.Response{data=model.User}
// @Failure      401  {object}  pkg.Response
// @Router       /user/profile [get]
func (h *userHandler) GetProfile(ctx iris.Context) {
	u, ok := httpx.RequireUser(ctx)
	if !ok {
		return
	}
	user, err := h.svc.GetByID(ctx.Request().Context(), u.ID)
	if err != nil {
		pkg.HandleError(ctx, err)
		return
	}
	pkg.Success(ctx, user.ToResponse())
}

// GetByID 获取指定用户信息
// @Summary      获取指定用户信息
// @Description  根据用户 ID 获取用户详细信息
// @Tags         用户
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id   path      string  true  "用户 ID"
// @Success      200  {object}  pkg.Response{data=model.User}
// @Failure      401  {object}  pkg.Response
// @Failure      404  {object}  pkg.Response
// @Router       /user/{id} [get]
func (h *userHandler) GetByID(ctx iris.Context) {
	id := ctx.Params().Get("id")
	if id == "" {
		pkg.Fail(ctx, pkg.NOT_FOUND, "用户 ID 不能为空")
		return
	}
	user, err := h.svc.GetByID(ctx.Request().Context(), id)
	if err != nil {
		pkg.HandleError(ctx, err)
		return
	}
	pkg.Success(ctx, user.ToResponse())
}

// List 用户列表
// @Summary      用户列表
// @Description  分页获取用户列表
// @Tags         用户
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        page     body   int  false  "页码"  default(1)
// @Param        page_size body   int  false  "每页数量"  default(20)
// @Success      200  {object}  pkg.Response{data=object{list=[]model.User}}
// @Failure      401  {object}  pkg.Response
// @Failure      403  {object}  pkg.Response
// @Router       /user/list [post]
func (h *userHandler) List(ctx iris.Context) {
	p, err := httpx.ReadListParams(ctx)
	if err != nil {
		return
	}
	users, err := h.svc.List(ctx.Request().Context(), p.Page, p.PageSize)
	if err != nil {
		pkg.HandleError(ctx, err)
		return
	}
	pkg.Success(ctx, iris.Map{"items": toUserResponses(users)})
}

// Search 搜索用户
// @Summary      搜索用户
// @Description  根据关键词和角色筛选用户
// @Tags         用户
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        q        body   string  false  "搜索关键词（用户名或邮箱）"
// @Param        role     body   string  false  "角色筛选"
// @Param        page     body   int     false  "页码"  default(1)
// @Param        page_size body   int     false  "每页数量"  default(20)
// @Success      200  {object}  pkg.Response{data=object{list=[]model.User}}
// @Failure      401  {object}  pkg.Response
// @Failure      403  {object}  pkg.Response
// @Router       /user/search [post]
func (h *userHandler) Search(ctx iris.Context) {
	var req struct {
		Keyword  string `json:"keyword"`
		Role     string `json:"role"`
		Page     int    `json:"page"`
		PageSize int    `json:"page_size"`
	}
	if err := ctx.ReadJSON(&req); err != nil {
		pkg.Fail(ctx, pkg.INVALID_PARAMS, err.Error())
		return
	}
	if req.Keyword == "" {
		req.Keyword = ctx.URLParam("q")
	}
	if req.Role == "" {
		req.Role = ctx.URLParam("role")
	}
	req.Page, req.PageSize = pkg.NormalizePagination(req.Page, req.PageSize)
	users, err := h.svc.Search(ctx.Request().Context(), req.Keyword, req.Role, req.Page, req.PageSize)
	if err != nil {
		pkg.HandleError(ctx, err)
		return
	}
	pkg.Success(ctx, iris.Map{"items": toUserResponses(users)})
}

// UpdateProfile 更新当前用户信息
// @Summary      更新当前用户信息
// @Description  更新当前登录用户的头像、昵称、简介
// @Tags         用户
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        body body object{username=string,display_name=string,avatar=string,bio=string} true "更新信息"
// @Success      200  {object}  pkg.Response
// @Failure      400  {object}  pkg.Response
// @Failure      401  {object}  pkg.Response
// @Router       /user/profile/update [post]
func (h *userHandler) UpdateProfile(ctx iris.Context) {
	var req struct {
		Username      *string `json:"username"`
		DisplayName   *string `json:"display_name"`
		Avatar        *string `json:"avatar"`
		Bio           *string `json:"bio"`
		CoverImage    *string `json:"cover_image"`
		ProfileLayout *string `json:"profile_layout"`
	}
	if err := ctx.ReadJSON(&req); err != nil {
		pkg.Fail(ctx, pkg.INVALID_PARAMS, err.Error())
		return
	}
	u, ok := httpx.RequireUser(ctx)
	if !ok {
		return
	}
	if err := h.svc.UpdateProfile(ctx.Request().Context(), u.ID, req.Username, req.DisplayName, req.Avatar, req.Bio, req.CoverImage, req.ProfileLayout); err != nil {
		pkg.HandleError(ctx, err)
		return
	}
	pkg.Success(ctx, nil)
}

// UpdateRole 修改用户角色
// @Summary      修改用户角色
// @Description  修改指定用户的角色
// @Tags         用户
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id   path      string  true  "用户 ID"
// @Param        body body      object{role=string}  true  "角色信息"
// @Success      200  {object}  pkg.Response
// @Failure      400  {object}  pkg.Response
// @Failure      401  {object}  pkg.Response
// @Failure      403  {object}  pkg.Response
// @Router       /user/{id}/role/update [post]
func (h *userHandler) UpdateRole(ctx iris.Context) {
	var req struct {
		Role string `json:"role"`
	}
	if err := ctx.ReadJSON(&req); err != nil {
		pkg.Fail(ctx, pkg.INVALID_PARAMS, err.Error())
		return
	}
	if err := h.svc.UpdateRole(ctx.Request().Context(), ctx.Params().Get("id"), req.Role); err != nil {
		pkg.HandleError(ctx, err)
		return
	}
	_ = h.audit.Record(ctx.Request().Context(), httpx.CurrentUserID(ctx), "user.role_update", ctx.Params().Get("id"), "role="+req.Role)
	pkg.Success(ctx, nil)
}

// Delete 删除用户
// @Summary      删除用户
// @Description  删除指定用户
// @Tags         用户
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id   path      string  true  "用户 ID"
// @Success      200  {object}  pkg.Response
// @Failure      401  {object}  pkg.Response
// @Failure      403  {object}  pkg.Response
// @Failure      404  {object}  pkg.Response
// @Router       /user/{id}/delete [post]
func (h *userHandler) Delete(ctx iris.Context) {
	if err := h.svc.Delete(ctx.Request().Context(), ctx.Params().Get("id")); err != nil {
		pkg.HandleError(ctx, err)
		return
	}
	_ = h.audit.Record(ctx.Request().Context(), httpx.CurrentUserID(ctx), "user.delete", ctx.Params().Get("id"), "")
	pkg.Success(ctx, nil)
}

// GetActivity 获取用户活跃度数据
// @Summary      获取用户活跃度数据
// @Description  获取指定用户某年的活跃度热力图数据
// @Tags         用户
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id   path      string  true  "用户 ID"
// @Param        year body      int     true  "年份"
// @Success      200  {object}  pkg.Response{data=model.ActivityResponse}
// @Failure      401  {object}  pkg.Response
// @Router       /user/{id}/activity [post]
func (h *userHandler) GetActivity(ctx iris.Context) {
	id := ctx.Params().Get("id")
	var req struct {
		Year int `json:"year"`
	}
	if err := ctx.ReadJSON(&req); err != nil || req.Year == 0 {
		req.Year = time.Now().Year()
	}
	activity, err := h.svc.GetActivity(ctx.Request().Context(), id, req.Year)
	if err != nil {
		pkg.HandleError(ctx, err)
		return
	}
	pkg.Success(ctx, activity)
}
