// Package container wires the application's repositories and services.
//
// It is deliberately split in two: New constructs the object graph and nothing
// else — no goroutines, no event subscriptions, no data mutation — while Start
// (runtime.go) launches the background workers. Construction must stay safe to
// call in tests without spawning goroutines that outlive them.
package container

import (
	"context"
	content "feedchamber/internal/content/service"
	core "feedchamber/internal/core/service"
	engagement "feedchamber/internal/engagement/service"
	growth "feedchamber/internal/growth/service"
	identity "feedchamber/internal/identity/service"
	ops "feedchamber/internal/ops/service"
	"time"

	"feedchamber/internal/config"
	"feedchamber/internal/db"
	"feedchamber/internal/pkg/eventbus"
	"feedchamber/internal/pkg/kvstore"
	"feedchamber/internal/plugin"
	"feedchamber/internal/repository"
	"feedchamber/internal/storage"

	"github.com/sirupsen/logrus"
)

// Container holds every repository and service used by the application.
// Fields are exported so the assembly in server/iris.go can pluck the
// dependencies it hands to the HTTP layer and the gateway.
type Container struct {
	// Infrastructure
	Config   config.Config
	Store    db.Store
	KV       kvstore.Store
	EventBus *eventbus.EventBus
	Storage  storage.Provider

	// MCP 是站点对外暴露的 MCP Server（P2）。Handler 挂应用根 /mcp，
	// Registry 供后台管理页读取工具启停状态。
	MCP MCPComponents

	// Transaction manager — one instance shared by every service that needs a
	// transaction, instead of a fresh one per constructor.
	Tx db.TransactionManager

	// Shared authorities handed in at startup (see Deps).
	PermissionSvc core.PermissionService
	SettingSvc    core.SettingService
	BannedSvc     identity.BannedService
	SpaceSvc      content.SpaceService
	// SessionSvc is the server-side session authority: Login mints credentials
	// through it and revocation paths (role change, password change, ban) delete
	// rows to sign users out.
	SessionSvc core.SessionStore

	// Repositories (alphabetical)
	AdminRepo         repository.AdminRepository
	AnnouncementRepo  repository.AnnouncementRepository
	AuditLogRepo      repository.AuditLogRepository
	BackupRepo        repository.BackupRepository
	BadgeRepo         repository.BadgeRepository
	BannedRepo        repository.BannedRepository
	CheckInRepo       repository.CheckInRepository
	ConversationRepo  repository.ConversationRepository
	ContentRepo       repository.ContentRepository
	CredentialRepo    repository.CredentialRepository
	DraftRepo         repository.DraftRepository
	FavoriteRepo      repository.FavoriteRepository
	FollowRepo        repository.FollowRepository
	GateRepo          repository.GateRepository
	GroupRepo         repository.GroupRepository
	InviteRepo        repository.InviteRepository
	LikeRepo          repository.LikeRepository
	MetaRepo          repository.MetaRepository
	ModerationRepo    repository.ModerationRepository
	MotionRepo        repository.MotionRepository
	NotificationRepo  repository.NotificationRepository
	OAuthRepo         repository.OAuthRepository
	PluginRepo        repository.PluginRepository
	SlotRepo          repository.SlotEntryRepository
	PluginSourceRepo  repository.PluginSourceRepository
	PluginInstallRepo repository.PluginInstallRepository
	PluginVersionRepo repository.PluginVersionRepository
	// 站点自定义层（P1）
	SnippetRepo    repository.SnippetRepository
	ThemeTokenRepo repository.ThemeTokenRepository
	NavItemRepo    repository.NavItemRepository
	HomeModuleRepo repository.HomeModuleRepository
	CustomPageRepo repository.CustomPageRepository
	// MCP 客户端（P3）：外部 MCP Server 登记
	MCPServerRepo repository.MCPServerRepository
	PostRepo      repository.PostRepository
	ReportRepo    repository.ReportRepository
	RevisionRepo  repository.RevisionRepository
	RoleRepo      repository.RoleRepository
	SettingRepo   repository.SettingRepository
	SpaceRepo     repository.SpaceRepository
	TagRepo       repository.TagRepository
	TopicReadRepo repository.TopicReadRepository
	UploadRepo    repository.UploadRepository
	UserRepo      repository.UserRepository
	UserBlockRepo repository.UserBlockRepository
	UserMFARepo   repository.UserMFARepository
	UserPrefRepo  repository.UserPreferenceRepository
	TrustRepo     repository.TrustRepository
	WatchRepo     repository.WatchRepository
	WebhookRepo   repository.WebhookRepository

	// Services (alphabetical)
	AdminSvc        ops.AdminService
	AnnouncementSvc ops.AnnouncementService
	AuditLogSvc     core.AuditLogService
	AuthSvc         identity.AuthService
	BackupSvc       ops.BackupService
	BadgeSvc        growth.BadgeService
	CheckInSvc      growth.CheckInService
	ContentSvc      content.ContentService
	DigestSvc       core.DigestService
	DraftSvc        content.DraftService
	EmailSvc        core.EmailService
	FavoriteSvc     engagement.FavoriteService
	FollowSvc       engagement.FollowService
	GateSvc         growth.GateService
	GroupSvc        identity.GroupService
	InviteSvc       identity.InviteService
	LeaderboardSvc  growth.LeaderboardService
	LikeSvc         engagement.LikeService
	MFASvc          identity.MFAService
	ModerationSvc   content.ModerationService
	MotionSvc       ops.MotionService
	NotificationSvc engagement.NotificationService
	OAuthSvc        identity.OAuthService
	PMSvc           engagement.PMService
	PluginSvc       ops.PluginService
	SlotSvc         ops.SlotService
	// PluginHost 托管 Node 子进程插件。New 只构造对象图，不拉起任何进程；
	// 真正拉起在 Start（runtime.go）。
	PluginHost   *plugin.Host
	CustomizeSvc ops.CustomizeService
	MCPServerSvc core.MCPServerService
	PostSvc      content.PostService
	ReportSvc    engagement.ReportService
	RevisionSvc  content.RevisionService
	RoleSvc      identity.RoleService
	TagSvc       content.TagService
	ThemeSvc     ops.ThemeService
	TrustSvc     growth.TrustService
	UploadSvc    ops.UploadService
	UserSvc      identity.UserService
	WatchSvc     engagement.WatchService
	UserBlockSvc engagement.UserBlockService
	WebhookSvc   ops.WebhookService
}

// New constructs the object graph. Services must be built in dependency order;
// repositories have no internal dependencies, so their order is irrelevant.
func New(d Deps) *Container {
	c := &Container{
		Config:        d.Config,
		Store:         d.Store,
		KV:            d.KV,
		EventBus:      d.EventBus,
		Storage:       d.Storage,
		Tx:            db.NewTransactionManager(d.Store),
		PermissionSvc: d.Permission,
		SettingSvc:    d.Setting,
		BannedSvc:     d.Banned,
		SpaceSvc:      d.Space,
		SessionSvc:    d.Sessions,
		MCP:           d.MCP,
	}

	// ── 1. Repositories ───────────────────────────────────────────
	c.AdminRepo = repository.NewAdminRepository(d.Store)
	c.AnnouncementRepo = repository.NewAnnouncementRepository(d.Store)
	c.AuditLogRepo = repository.NewAuditLogRepository(d.Store)
	c.BackupRepo = repository.NewBackupRepository(d.Store)
	c.BadgeRepo = repository.NewBadgeRepository(d.Store)
	c.BannedRepo = repository.NewBannedRepository(d.Store)
	c.CheckInRepo = repository.NewCheckInRepository(d.Store)
	c.ConversationRepo = repository.NewConversationRepository(d.Store)
	c.ContentRepo = repository.NewContentRepository(d.Store)
	c.CredentialRepo = repository.NewCredentialRepository(d.Store)
	c.DraftRepo = repository.NewDraftRepository(d.Store)
	c.FavoriteRepo = repository.NewFavoriteRepository(d.Store)
	c.FollowRepo = repository.NewFollowRepository(d.Store)
	c.GateRepo = repository.NewGateRepository(d.Store)
	c.GroupRepo = repository.NewGroupRepository(d.Store)
	c.InviteRepo = repository.NewInviteRepository(d.Store)
	c.LikeRepo = repository.NewLikeRepository(d.Store)
	c.MetaRepo = repository.NewMetaRepository(d.Store)
	c.ModerationRepo = repository.NewModerationRepository(d.Store)
	c.MotionRepo = repository.NewMotionRepository(d.Store)
	c.NotificationRepo = repository.NewNotificationRepository(d.Store)
	c.OAuthRepo = repository.NewOAuthRepository(d.Store)
	c.PluginRepo = repository.NewPluginRepository(d.Store)
	c.SlotRepo = repository.NewSlotEntryRepository(d.Store)
	c.PluginSourceRepo = repository.NewPluginSourceRepository(d.Store)
	c.PluginInstallRepo = repository.NewPluginInstallRepository(d.Store)
	c.PluginVersionRepo = repository.NewPluginVersionRepository(d.Store)
	c.SnippetRepo = repository.NewSnippetRepository(d.Store)
	c.ThemeTokenRepo = repository.NewThemeTokenRepository(d.Store)
	c.NavItemRepo = repository.NewNavItemRepository(d.Store)
	c.HomeModuleRepo = repository.NewHomeModuleRepository(d.Store)
	c.CustomPageRepo = repository.NewCustomPageRepository(d.Store)
	c.MCPServerRepo = repository.NewMCPServerRepository(d.Store)
	c.PostRepo = repository.NewPostRepository(d.Store)
	c.ReportRepo = repository.NewReportRepository(d.Store)
	c.RevisionRepo = repository.NewRevisionRepository(d.Store)
	c.RoleRepo = repository.NewRoleRepository(d.Store)
	c.SettingRepo = repository.NewSettingRepository(d.Store)
	c.SpaceRepo = repository.NewSpaceRepository(d.Store)
	c.TagRepo = repository.NewTagRepository(d.Store)
	c.TopicReadRepo = repository.NewTopicReadRepository(d.Store)
	c.UploadRepo = repository.NewUploadRepository(d.Store)
	c.UserRepo = repository.NewUserRepository(d.Store)
	c.UserBlockRepo = repository.NewUserBlockRepository(d.Store)
	c.UserMFARepo = repository.NewUserMFARepository(d.Store)
	c.UserPrefRepo = repository.NewUserPreferenceRepository(d.Store)
	c.TrustRepo = repository.NewTrustRepository(d.Store)
	c.WatchRepo = repository.NewWatchRepository(d.Store)
	c.WebhookRepo = repository.NewWebhookRepository(d.Store)

	// ── 2. Services (dependency order matters) ────────────────────

	// Leaf services: depend only on repositories or infrastructure.
	c.InviteSvc = identity.NewInviteService(c.InviteRepo)
	c.RoleSvc = identity.NewRoleService(c.RoleRepo)
	c.DraftSvc = content.NewDraftService(c.DraftRepo)
	c.ThemeSvc = ops.NewThemeService(c.UserPrefRepo)
	c.LeaderboardSvc = growth.NewLeaderboardService(c.UserRepo)
	c.BadgeSvc = growth.NewBadgeService(c.BadgeRepo, c.UserRepo)
	c.AuditLogSvc = core.NewAuditLogService(c.AuditLogRepo)
	c.PluginSvc = ops.NewPluginService(c.PluginRepo, c.PluginSourceRepo, c.PluginInstallRepo, c.AuditLogSvc, c.PluginVersionRepo)
	c.SlotSvc = ops.NewSlotService(c.SlotRepo, c.AuditLogSvc)
	c.CustomizeSvc = ops.NewCustomizeService(
		c.SnippetRepo, c.ThemeTokenRepo, c.NavItemRepo, c.HomeModuleRepo, c.CustomPageRepo, c.AuditLogSvc, c.Tx)
	c.MCPServerSvc = core.NewMCPServerService(c.MCPServerRepo, c.AuditLogSvc)
	c.EmailSvc = core.NewEmailService(c.SettingSvc, d.KV)
	c.MFASvc = identity.NewMFAService(c.UserMFARepo, c.SettingSvc, d.KV)
	c.UserSvc = identity.NewUserService(c.UserRepo, c.SessionSvc, c.PermissionSvc, c.Tx)
	c.GroupSvc = identity.NewGroupService(c.GroupRepo, c.PermissionSvc)
	c.TrustSvc = growth.NewTrustService(c.UserRepo, c.TrustRepo, c.SettingSvc, d.KV)
	c.GateSvc = growth.NewGateService(c.GateRepo, c.UserRepo, c.TrustRepo, d.KV)
	c.UserBlockSvc = engagement.NewUserBlockService(c.UserBlockRepo, c.UserRepo)
	c.FavoriteSvc = engagement.NewFavoriteService(c.FavoriteRepo, c.PostRepo)
	c.FavoriteSvc.SetTrustService(c.TrustSvc)
	c.FollowSvc = engagement.NewFollowService(c.FollowRepo, c.UserRepo, c.EventBus)
	c.UploadSvc = ops.NewUploadService(c.UploadRepo, d.Storage, c.SettingSvc)
	c.OAuthSvc = identity.NewOAuthService(c.UserRepo, c.OAuthRepo, c.SettingSvc, d.KV)
	c.TagSvc = content.NewTagService(c.TagRepo, c.Tx, d.KV)
	c.AnnouncementSvc = ops.NewAnnouncementService(c.AnnouncementRepo, c.Tx)
	c.WebhookSvc = ops.NewWebhookService(c.WebhookRepo)
	c.BackupSvc = ops.NewBackupService(c.BackupRepo, d.Storage, d.Store, c.SettingSvc)
	c.RevisionSvc = content.NewRevisionService(c.RevisionRepo, c.PostRepo, c.ContentRepo, c.Tx, c.PermissionSvc)

	// Auth needs most of the above. BindSystemGroupSync hooks group membership
	// onto role changes afterwards, so Auth stays ignorant of Group.
	c.AuthSvc = identity.NewAuthService(identity.AuthServiceDeps{
		Users:    c.UserRepo,
		Creds:    c.CredentialRepo,
		Meta:     c.MetaRepo,
		Settings: c.SettingSvc,

		Ban:    c.BannedSvc,
		Invite: c.InviteSvc,
		User:   c.UserSvc,
		MFA:    c.MFASvc,
		Email:  c.EmailSvc,

		Tx:       c.Tx,
		Sessions: c.SessionSvc,
		Security: d.Security,
		Bus:      c.EventBus,
	})
	identity.BindSystemGroupSync(c.GroupSvc, c.UserSvc, c.AuthSvc)

	c.NotificationSvc = engagement.NewNotificationService(c.NotificationRepo, d.KV, c.EmailSvc, c.UserRepo, c.SettingSvc, c.UserBlockSvc)
	c.PMSvc = engagement.NewPMService(c.ConversationRepo, c.UserRepo, c.NotificationSvc, c.UserBlockSvc)

	// Moderation must exist before Post/Content, which consult it pre-persist.
	c.ModerationSvc = content.NewModerationService(c.ModerationRepo, c.PostRepo, c.ContentRepo, c.SettingSvc, c.EventBus)
	c.ModerationSvc.SetTrustService(c.TrustSvc)
	// 外部审核优先走 MCP（P3）；未配置审核用途的 MCP Server 时自动回退 HTTP 契约。
	c.ModerationSvc.SetMCPServerService(c.MCPServerSvc)

	c.WatchSvc = engagement.NewWatchService(c.WatchRepo, c.TagRepo, c.EventBus)

	c.PostSvc = content.NewPostService(content.PostServiceDeps{
		Posts:      c.PostRepo,
		Contents:   c.ContentRepo,
		TopicReads: c.TopicReadRepo,
		Revisions:  c.RevisionRepo,
		Users:      c.UserRepo,
		SpaceRepo:  c.SpaceRepo,

		Ban:        c.BannedSvc,
		Moderation: c.ModerationSvc,
		Settings:   c.SettingSvc,
		Perms:      c.PermissionSvc,
		Blocks:     c.UserBlockSvc,
		Badges:     c.BadgeSvc,
		Gate:       c.GateSvc,

		Store: d.Store,
		KV:    d.KV,
		Bus:   c.EventBus,
	})
	// Trust level is read back by PostService; the setter breaks what would
	// otherwise be a construction cycle (Trust ← Post ← Trust).
	c.PostSvc.SetTrustService(c.TrustSvc)

	c.ContentSvc = content.NewContentService(content.ContentServiceDeps{
		Contents:  c.ContentRepo,
		Posts:     c.PostRepo,
		Users:     c.UserRepo,
		Revisions: c.RevisionRepo,

		Ban:        c.BannedSvc,
		Moderation: c.ModerationSvc,
		Settings:   c.SettingSvc,
		Watch:      c.WatchSvc,
		Perms:      c.PermissionSvc,
		Trust:      c.TrustSvc,
		Gate:       c.GateSvc,
		PostView:   c.PostSvc,

		Tx:  c.Tx,
		Bus: c.EventBus,
	})

	c.LikeSvc = engagement.NewLikeService(c.LikeRepo, c.ContentRepo, c.PostRepo, c.UserRepo, c.EventBus, c.BadgeSvc)
	c.LikeSvc.SetTrustService(c.TrustSvc)
	c.CheckInSvc = growth.NewCheckInService(c.CheckInRepo, c.UserRepo, c.Tx, c.BadgeSvc)
	c.CheckInSvc.SetTrustService(c.TrustSvc)
	c.ReportSvc = engagement.NewReportService(c.ReportRepo, c.PostRepo, c.ContentRepo, c.BannedSvc, c.EventBus)
	// 举报处置要「删目标走业务链路 + 重算作者 XP」；Post/Content/Trust 都已在上面构造好。
	if rs, ok := c.ReportSvc.(interface {
		SetDeleteDeps(content.PostService, content.ContentService, growth.TrustService)
	}); ok {
		rs.SetDeleteDeps(c.PostSvc, c.ContentSvc, c.TrustSvc)
	}
	c.MotionSvc = ops.NewMotionService(
		c.MotionRepo, c.PostRepo, c.ContentRepo, c.UserRepo, c.SpaceRepo,
		c.ReportSvc, c.PermissionSvc, c.BannedSvc, c.EventBus,
	)
	c.AdminSvc = ops.NewAdminService(c.AdminRepo, c.UserRepo, c.PostRepo, d.KV, c.SessionSvc, c.PermissionSvc, c.Tx)
	c.DigestSvc = core.NewDigestService(c.UserPrefRepo, c.UserRepo, c.PostRepo, c.WatchRepo, c.EmailSvc, c.SettingSvc)

	// 插件宿主：只构造，不启动。OnStatus 落库放到 goroutine 里——
	// 它在 supervisor 的重启 goroutine 上同步执行，同步写库会拖慢退避节奏。
	c.PluginHost = plugin.NewHostWithOptions(plugin.HostOptions{
		PluginRoot: "./plugins",
		// PLUGIN_WATCH=true 时用 node --watch 拉起插件：改插件代码后 node 自己
		// 重启子进程，宿主与 IPC 管道都不用动。默认关——watch 下崩溃不会触发
		// superviseLoop 的退避重启（父进程不退出），只适合开发期。
		Watch: d.Config.PluginWatch,
		// APIDepsFor 把真实 service 适配成宿主 API 的七个接缝。漏了这一项，
		// StartPlugin 里的 RegisterAPIs 永不执行，9 个 api.* 方法全是空壳。
		APIDepsFor: func(pluginID string, caps plugin.CapabilitySet) plugin.APIDeps {
			return newPluginAPIDeps(c, pluginID, caps)
		},
		OnStatus: func(pluginID, status, lastError string) {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				if err := c.PluginSvc.SetRuntimeStatus(ctx, pluginID, status, lastError); err != nil {
					logrus.WithError(err).Warnf("plugin: 记录 %s 状态 %s 失败", pluginID, status)
				}
			}()
		},
	})

	// 后台管理动作（装/启/停/删）必须驱动 Host，而不只是写库。
	// hostRuntime 固定用 context.Background() 拉起子进程，避免 HTTP 请求
	// ctx 结束时把插件一起杀掉（exec.CommandContext 的语义）。
	c.PluginSvc.SetRuntime(hostRuntime{host: c.PluginHost})
	// 代码拉取与依赖安装（git clone --depth 1 + npm install --omit=dev）。
	// 未注入时 Install 只登记，不拉代码。
	c.PluginSvc.SetFetcher(ops.NewExecPluginFetcher())

	return c
}
