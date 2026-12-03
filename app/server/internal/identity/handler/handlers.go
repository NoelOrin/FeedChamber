package handler

// Handlers 是本域 HTTP 层的聚合体。
//
// 只装配本域 handler 所需的服务；跨域依赖以该域导出的 Service 接口显式列出，
// 因此"这个域的 HTTP 层依赖什么"在本文件内可读完。
type Handlers struct {
	Auth   AuthHandler
	MFA    MFAHandler
	Invite InviteHandler
	User   UserHandler
	Role   RoleHandler
	Group  GroupHandler
	Banned BannedHandler
	OAuth  *OAuthHandler
}

// New 装配本域的 handler。
func New(d *Deps) *Handlers {
	return &Handlers{
		Auth:   newAuthHandler(d.Auth, d.Sessions, d.Email, d.AuditLog),
		MFA:    newMFAHandler(d.MFA, d.Auth, d.User, d.Sessions),
		Invite: newInviteHandler(d.Invite),
		User:   newUserHandler(d.User, d.AuditLog),
		Role:   newRoleHandler(d.Role),
		Group:  newGroupHandler(d.Group),
		Banned: newBannedHandler(d.Banned, d.User, d.Permission, d.Setting, d.AuditLog),
		OAuth:  NewOAuthHandler(d.OAuth, d.Banned, d.Sessions),
	}
}
