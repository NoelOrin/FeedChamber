package handler

// Handlers 是本域 HTTP 层的聚合体。
//
// 只装配本域 handler 所需的服务；跨域依赖以该域导出的 Service 接口显式列出，
// 因此"这个域的 HTTP 层依赖什么"在本文件内可读完。
type Handlers struct {
	Like         LikeHandler
	Favorite     FavoriteHandler
	Follow       FollowHandler
	Watch        WatchHandler
	UserBlock    UserBlockHandler
	Notification NotificationHandler
	PM           PMHandler
	Report       ReportHandler
}

// New 装配本域的 handler。
func New(d *Deps) *Handlers {
	return &Handlers{
		Like:         newLikeHandler(d.Like),
		Favorite:     newFavoriteHandler(d.Favorite),
		Follow:       newFollowHandler(d.Follow),
		Watch:        newWatchHandler(d.Watch),
		UserBlock:    newUserBlockHandler(d.UserBlock),
		Notification: newNotificationHandler(d.Notification, d.KV, d.Setting),
		PM:           newPMHandler(d.PM),
		Report:       newReportHandler(d.Report, d.AuditLog),
	}
}
