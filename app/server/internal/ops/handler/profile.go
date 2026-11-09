package handler

import (
	"feedchamber/internal/engagement/service"
	growthsvc "feedchamber/internal/growth/service"
	pkgsvc "feedchamber/internal/identity/service"
	"feedchamber/internal/pkg"

	"github.com/kataras/iris/v12"
)

// ProfileHandler 装配「用户公开主页」与「管理员设级」这两个跨域读/写模型。
//
// 为什么在 ops 而不是 identity：两者都必须同时触达 identity（用户本体）与
// 另外两个域——公开主页要问 engagement「我是否关注了他」，设级要问 growth
// 「把这个用户定到第几级」。identity 是这三个域里序号最低的，让它反过来依赖
// growth/engagement 会形成域间环。ops 是最高层，天然可以组合低层域，这正是它
// 存在的意义：跨域视图收敛在这里，而不是把依赖方向掰弯。
type ProfileHandler interface {
	GetPublicProfile(ctx iris.Context)
	UpdateTrustLevel(ctx iris.Context)
}

type profileHandler struct {
	users  pkgsvc.UserService
	follow service.FollowService
	trust  growthsvc.TrustService
}

func newProfileHandler(users pkgsvc.UserService, follow service.FollowService, trust growthsvc.TrustService) ProfileHandler {
	return &profileHandler{users: users, follow: follow, trust: trust}
}

// GetPublicProfile 获取用户公开主页
// @Summary      用户公开主页
// @Description  返回公开资料；登录用户额外得到 is_following
// @Tags         用户
// @Accept       json
// @Produce      json
// @Param        id   path      string  true  "用户 ID"
// @Success      200  {object}  pkg.Response{data=model.PublicProfileResponse}
// @Failure      404  {object}  pkg.Response
// @Router       /user/{id}/profile [get]
func (h *profileHandler) GetPublicProfile(ctx iris.Context) {
	id := ctx.Params().Get("id")
	profile, err := h.users.GetPublicProfile(ctx.Request().Context(), id)
	if err != nil {
		pkg.HandleError(ctx, err)
		return
	}
	viewerID, _ := ctx.Values().Get(pkg.CtxUserID).(string) // safe zero-value ("") on absent key
	if viewerID != "" && h.follow != nil {
		isFollowing, _ := h.follow.IsFollowing(ctx.Request().Context(), viewerID, id)
		profile.IsFollowing = isFollowing
	}
	pkg.Success(ctx, profile)
}

// UpdateTrustLevel 更新用户信任等级
// @Summary      更新用户信任等级
// @Tags         用户
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Router       /user/{id}/trust_level/update [post]
func (h *profileHandler) UpdateTrustLevel(ctx iris.Context) {
	var req struct {
		Level int `json:"level"`
		// Manual 缺省为 true（手工设级）；显式传 false 表示解除手工锁定并回到自动求值。
		Manual *bool `json:"manual"`
	}
	if err := ctx.ReadJSON(&req); err != nil {
		pkg.Fail(ctx, pkg.INVALID_PARAMS, err.Error())
		return
	}
	if h.trust == nil {
		pkg.Fail(ctx, pkg.INTERNAL_ERROR, "信任等级服务未启用")
		return
	}
	manual := true
	if req.Manual != nil {
		manual = *req.Manual
	}
	if err := h.trust.SetManualLevel(ctx.Request().Context(), ctx.Params().Get("id"), req.Level, manual); err != nil {
		pkg.HandleError(ctx, err)
		return
	}
	pkg.Success(ctx, nil)
}
