package router

import (
	"feedchamber/internal/middleware"
	"feedchamber/internal/model"

	"github.com/kataras/iris/v12"
)

// gateRoutes 是门控规则引擎的后台配置面，整段挂 gate:manage。
func (r *reg) gateRoutes() {
	protected, h, deps := r.protected, r.h, r.deps

	protected.PartyFunc("/admin/gates", func(a iris.Party) {
		a.Use(middleware.RequirePermission(deps, model.PermGateManage))
		a.Post("/meta", h.Growth.Gate.Meta)
		a.Post("/list", h.Growth.Gate.ListRules)
		a.Post("/save", h.Growth.Gate.SaveRule)
		a.Post("/{id}/delete", h.Growth.Gate.DeleteRule)
		a.Post("/defaults/list", h.Growth.Gate.ListDefaults)
		a.Post("/defaults/save", h.Growth.Gate.SaveDefault)
		a.Post("/simulate", h.Growth.Gate.Simulate)
	})
}
