package handler

// Handlers 是本域 HTTP 层的聚合体。
//
// 只装配本域 handler 所需的服务；跨域依赖以该域导出的 Service 接口显式列出，
// 因此"这个域的 HTTP 层依赖什么"在本文件内可读完。
type Handlers struct {
	Upload       UploadHandler
	Motion       MotionHandler
	Admin        AdminHandler
	Announcement AnnouncementHandler
	SEO          SEOHandler
	Webhook      WebhookHandler
	Realtime     RealtimeHandler
	Backup       BackupHandler
	Trash        TrashHandler
	Theme        ThemeHandler
	Plugin       PluginHandler
	Slot         SlotHandler
	Customize    CustomizeHandler
	Home         HomeHandler
	Profile      ProfileHandler
	History      HistoryHandler
}

// New 装配本域的 handler。
func New(d *Deps) *Handlers {
	return &Handlers{
		Upload:       newUploadHandler(d.Upload),
		Motion:       newMotionHandler(d.Motion, d.AuditLog),
		Admin:        newAdminHandler(d.Admin, d.AuditLog),
		Announcement: newAnnouncementHandler(d.Announcement),
		SEO:          newSEOHandler(d.Post, d.Space, d.Tag, d.Setting),
		Webhook:      newWebhookHandler(d.Webhook),
		Realtime:     newRealtimeHandler(d.KV),
		Backup:       newBackupHandler(d.Backup),
		Trash:        newTrashHandler(d.Post, d.Content, d.AuditLog),
		Theme:        newThemeHandler(d.Theme),
		Plugin:       newPluginHandler(d.Plugin),
		Slot:         newSlotHandler(d.Slot, d.Trust),
		Customize:    newCustomizeHandler(d.Customize, d.Trust),
		Home:         newHomeHandler(d.User, d.Follow, d.Announcement),
		Profile:      newProfileHandler(d.User, d.Follow, d.Trust),
		// 浏览记录是「跨域读模型」：读的是 content 域的 PostService，
		// 但对外是用户中心的私有面，归 ops。
		History: newHistoryHandler(d.Post),
	}
}
