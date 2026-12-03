package handler

// Handlers 是本域 HTTP 层的聚合体。
//
// 只装配本域 handler 所需的服务；跨域依赖以该域导出的 Service 接口显式列出，
// 因此"这个域的 HTTP 层依赖什么"在本文件内可读完。
type Handlers struct {
	CheckIn     CheckInHandler
	Leaderboard LeaderboardHandler
	Badge       BadgeHandler
	Trust       TrustHandler
	Gate        GateHandler
}

// New 装配本域的 handler。
func New(d *Deps) *Handlers {
	return &Handlers{
		CheckIn:     newCheckInHandler(d.CheckIn),
		Leaderboard: newLeaderboardHandler(d.Leaderboard),
		Badge:       newBadgeHandler(d.Badge),
		Trust:       newTrustHandler(d.Trust, d.AuditLog),
		Gate:        newGateHandler(d.Gate, d.AuditLog),
	}
}
