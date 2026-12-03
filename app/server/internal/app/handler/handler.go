package handler

import (
	content "feedchamber/internal/content/handler"
	core "feedchamber/internal/core/handler"
	engagement "feedchamber/internal/engagement/handler"
	growth "feedchamber/internal/growth/handler"
	identity "feedchamber/internal/identity/handler"
	"feedchamber/internal/mcp"
	ops "feedchamber/internal/ops/handler"
)

// Handler 是各域 HTTP 聚合体的组合根视图。
//
// 每个域自己装配自己的 handler（见 internal/<domain>/handler/handlers.go），
// 这里只把它们并成一个路由层可用的结构。新增一个域不会让本文件变成上帝对象：
// 只多一行域字段，域内部接线仍在该域内。
type Handler struct {
	Core       *core.Handlers
	Identity   *identity.Handlers
	Growth     *growth.Handlers
	Engagement *engagement.Handlers
	Content    *content.Handlers
	Ops        *ops.Handlers

	// MCP 是站点对外暴露的 MCP Server 协议入口。它不是 iris handler，
	// 自带 Serve(ctx) 方法：MCP 必须回 JSON-RPC 而非论坛信封。
	MCP *mcp.Handler

	healthDeps HealthDeps
}

// Deps 汇总各域 HTTP 层的依赖，由 composition root（server/wiring.go）从容器填入。
//
// 分域成组而不是单个 40 字段的大结构体：漏接线仍是编译错误，
// 但「某个域依赖什么」能在该域的 Deps 里读完。
type Deps struct {
	Core       core.Deps
	Identity   identity.Deps
	Growth     growth.Deps
	Engagement engagement.Deps
	Content    content.Deps
	Ops        ops.Deps

	MCP *mcp.Handler

	Health HealthDeps
}

// New 逐域装配 HTTP 层。
//
// 后台 worker 的生命周期不在这里：它属于 container.Runtime，
// 由 server/iris.go 启动与关停。
func New(d *Deps) *Handler {
	return &Handler{
		Core:       core.New(&d.Core),
		Identity:   identity.New(&d.Identity),
		Growth:     growth.New(&d.Growth),
		Engagement: engagement.New(&d.Engagement),
		Content:    content.New(&d.Content),
		Ops:        ops.New(&d.Ops),
		MCP:        d.MCP,
		healthDeps: d.Health,
	}
}
