package router

import (
	"feedchamber/internal/middleware"
	"feedchamber/internal/model"

	"github.com/kataras/iris/v12"
)

// accessRoutes 权限面：角色、权限（含版面级权限）、用户组。
func (r *reg) accessRoutes() {
	protected, h, deps := r.protected, r.h, r.deps

	// ── Role ──────────────────────────────────────────────────
	protected.PartyFunc("/role", func(r iris.Party) {
		r.Post("/list", h.Identity.Role.List)
		r.Post("/create", h.Identity.Role.Create)
		r.Post("/{id}/update", h.Identity.Role.Update)
		r.Post("/{id}/delete", h.Identity.Role.Delete)
	})

	// ── Permission ────────────────────────────────────────────
	protected.PartyFunc("/permission", func(p iris.Party) {
		p.Post("/list", middleware.RequirePermission(deps, model.PermRoleRead), h.Core.Permission.ListPermissions)
		p.Post("/role", middleware.RequirePermission(deps, model.PermRoleRead), h.Core.Permission.GetRolePermissions)
		p.Post("/sync", middleware.RequirePermission(deps, model.PermRoleManage), h.Core.Permission.SyncRolePermissions)
		p.Post("/space", middleware.RequirePermission(deps, model.PermRoleRead), h.Core.Permission.GetSpaceRolePermissions)
		p.Post("/space/effective", middleware.RequirePermission(deps, model.PermRoleRead), h.Core.Permission.GetEffectiveSpaceRolePermissions)
		p.Post("/space/tree", middleware.RequirePermission(deps, model.PermRoleRead), h.Core.Permission.GetSpacePermissionsTree)
		p.Post("/space/sync", middleware.RequirePermission(deps, model.PermRoleManage), h.Core.Permission.SyncSpaceRolePermissions)
		p.Post("/space/clear", middleware.RequirePermission(deps, model.PermRoleManage), h.Core.Permission.ClearSpaceRolePermissions)
	})

	// ── Groups ────────────────────────────────────────────────
	protected.PartyFunc("/groups", func(g iris.Party) {
		g.Post("/list", h.Identity.Group.List)
		g.Post("/create", h.Identity.Group.Create)
		g.Post("/{id}/update", h.Identity.Group.Update)
		g.Post("/{id}/delete", h.Identity.Group.Delete)
		g.Post("/{id}/members/list", h.Identity.Group.ListMembers)
		g.Post("/{id}/members/add", h.Identity.Group.AddMember)
		g.Post("/{id}/members/remove", h.Identity.Group.RemoveMember)
		g.Post("/{id}/permissions", h.Identity.Group.GetPermissions)
		g.Post("/{id}/permissions/sync", h.Identity.Group.SyncPermissions)
	})
}
