package handler

// Handlers 是本域 HTTP 层的聚合体。
//
// 只装配本域 handler 所需的服务；跨域依赖以该域导出的 Service 接口显式列出，
// 因此"这个域的 HTTP 层依赖什么"在本文件内可读完。
type Handlers struct {
	Permission PermissionHandler
	Setting    SettingHandler
	MCPServer  MCPServerHandler
}

// New 装配本域的 handler。
func New(d *Deps) *Handlers {
	return &Handlers{
		Permission: newPermissionHandler(d.Permission, d.AuditLog),
		Setting:    newSettingHandler(d.Setting, d.AuditLog, d.Email),
		MCPServer:  newMCPServerHandler(d.MCPServer),
	}
}
