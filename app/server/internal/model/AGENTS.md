# Model 层

纯数据结构体定义，无业务逻辑。

## 约定

- 每个文件定义一个或多个相关的结构体
- SQL 标签用 `gorm:"..."`
- JSON 序列化用 `json:"..."`，敏感字段加 `json:"-"` (如 Password)
- 自定义表名通过 `TableName() string` 方法
- 种子数据用包级变量 (如 `DefaultRoles`, `DefaultPermissions`)
- 缓存用包级 map + `LoadXxxCache()` 函数 (如 roleCache)
- DTO/ListItem 结构体用于列表查询的扁平化输出

## 文件列表

| 文件 | 模型 | 说明 |
|------|------|------|
| user.go | User, UserResponse, PublicUser | 用户，含 ID Hook、`ToResponse` / `ToPublic`。等级与 XP 是派生缓存：`TrustLevel` 为数值、`TotalXP`（列/JSON 均为 `total_xp`；`total_points` 兼容别名已在 P4 下线）、`LevelEvaluatedAt` / `LevelMetrics` / `LevelManual`。只有 `TrustService.Recompute` 可以写这些字段 |
| post.go | Post, PostListItem, PostDetail | 帖子实体 + 列表 DTO + 详情 DTO (含作者/版面名/统计/正文)。`FeaturedAt` 非空即精华，是 XP 指标 `featured_post_count` 的唯一来源；`MinLevel` 是单帖可见性覆盖（0=继承版面） |
| content.go | Content, ContentListItem | 内容实体 + 内容列表 DTO |
| space.go | Space | 版面（图标/slug/排序/启禁）+ 可见性策略 `Visibility`(public/login/level) / `MinLevel`；旧的 `AuthRequired` 仅兼容旧库，启动时迁移后清零 |
| tag.go | Tag, PostTag | 标签 + 帖子-标签多对多 |
| role.go | Role | 角色 + 进程级缓存（`LoadRoleCache`, `IsValidRole`, `HasBanRole`） |
| permission.go | Permission, RolePermission | 权限定义 + 角色-权限关联 + 默认映射（admin/moderator/user/ban） |
| like.go | ContentLike | 内容点赞记录 |
| favorite.go | PostFavorite | 收藏记录 |
| follow.go | UserFollow | 关注关系 |
| upload.go | Upload | 上传文件记录 |
| notification.go | Notification | 通知 |
| report.go | Report | 举报 |
| setting.go | Setting | 系统设置 (key-value) + `DefaultSettings` + setting key 常量。`DefaultSettings` 是「默认值」的唯一落库来源：只写代码不写这里，读取会永远落回各处的硬默认（`trust_tl0_require_approval` 曾因此默认 true，把 TL0 用户的新帖静默改成待审） |
| credential.go | Credential | 密码凭证表（独立于 User） |
| banned.go | Banned | 禁言记录（全局/版面级，含过期时间自动解禁） |
| checkin.go | CheckIn | 每日签到。`PointsEarned` 是旧版签到积分的遗留列，自 2026-10-29 起恒为 0，不参与 XP 求值 |
| announcement.go | Announcement | 公告（含显示类型/置顶/过期时间） |
| oauth.go | OAuthUser, OAuthProvider | 社交登录绑定 + 提供商配置 |
| moderation.go | ContentModeration, ModerationRule, ModerationConfig | 内容审核模型（H-02 已迁移未启用）。另含文章审核模式常量：`ModerationMode{Off,Async,External,Manual}`、`DefaultModerationMode=async`、`ParseModerationMode`（读取侧回落默认值）与 `ValidModerationMode`（写入侧校验），模式本身存系统设置 `moderation_mode`，不在这三张表里 |
| meta.go | Meta | 键值元数据表（R-05 强制改密标记等） |
| gate.go | GateRule, GateDomainDefault, GateCondition | 门控规则引擎：5 个能力域（`GateDomain*`）、固定谓词字段（`GateField*` + `GateFieldOps` / `GateWindowMetrics`）、4 个动作（`GateAction*`）、首启 seed（`DefaultGateRules` / `DefaultGateDomainDefaults`）。条件与动作参数都是 JSON 字符串，谓词集固定、不提供自由表达式 |
| slot_entry.go | SlotEntry | 壳层插槽条目。11 个插槽枚举 + 5 种 Kind（`text`/`link`/`image`/`divider`/`widget`，**刻意不含 html**）。`Enabled` 刻意不带 gorm `default:true`——带默认值时 Create 传 false 会被覆盖成 true；默认启用由 service 层用 `*bool` 三态表达 |
| trust.go | XPRule, XPStreakBonus, TrustLevel, XPAdjustment, LevelMetrics | XP / 等级体系：指标注册表（`Metric*` 常量 + `XPMetricLabels`）、指标→XP 规则、连续签到阶梯、等级定义、人工调整账本。首启 seed 用 `DefaultXPRules` / `DefaultXPStreakBonuses` / `DefaultTrustLevels` |

> **关注目标类型只有 `post` / `tag`**：`watch.go` 的 `WatchTargetSpace` 已于 2026-10-28 删除（产品决定，与「关注话题」语义重叠），`validTargetType` 不再接受 `"space"`，存量行见 `db/migrations/cleanup_space_watches.sql`。
>
> 上表为早期模块，未覆盖全部（现共 49 个模型文件 / 68 个 struct）。另含：`space.go`(SpaceRolePermission)、`group.go`(Group/Member/Permission)、`session.go`、`apikey.go`、`mfa.go`、`oauth_client.go`/`oauth_authorize.go`/`oauth_token.go`、`conversation.go`/`message.go`、`webhook.go`、`plugin.go`、`backup.go`、`draft.go`、`revision.go`、`badge.go`、`theme.go`/`user_preference.go`、`invite.go`、`watch.go`、`user_block.go`、`security_event.go`/`login_history.go`、`upload.go`、`import_map.go` 等。

> 2026-10-29：项目更名为 Feed Chamber（Go module `feedchamber`、npm `@feedchamber/*`、镜像 `feedchamber-*`）。

## OAuth Provider 对外可用（2026-12-03）

- `oauth_grant.go`（新）：`OAuthGrant` 记录「资源拥有者已同意某客户端」，
  唯一索引 `(user_id, client_id)`。authorize 命中它且 scope 未收缩时跳过同意页；
  撤销后下一次 authorize 重新要求同意。
- `oauth_authorize.go`：授权码行新增 `State` / `CodeChallenge` / `CodeChallengeMethod`，
  兑换时校验 state 与 PKCE verifier。
- `oauth_token.go`：新增 `RefreshTokenHash`（列名 `refresh_token`，`json:"-"`），
  与 access token 同表；refresh 是 opaque `of_rt_` 串，库里只存哈希。
- `setting.go`：`DefaultSettings` 新增 `oauth_refresh_token_ttl`（默认 2592000 = 30d）。
  **只写 `pkg/settings.go` 的读取而不登记这里，后台设置页就永远改不到它**。

## 主题 token 与 meta 标记（2026-10-30）

- `ThemeToken` 的身份是 `(token, mode)`（`idx_theme_token_mode` 复合唯一索引）：同一 token 可分别覆盖明亮与暗色，规范要求「同时作用于两种模式或明确指定其一」。
- `MetaSeededRolePermissionCodes`（`seeded_role_permission_codes`）记录「已应用过的默认权限码」：升级补齐只补新码，管理员撤销的默认权限不会在重启时复活（R-04）。

## 插件安装记录与版本历史（2026-11-05）

- `plugin_install.go`：`PluginInstall` 增 `Checksum`（插件目录内容 sha256，排除 node_modules/.git）。
- `plugin_version.go`：`PluginVersion` 是安装/升级/回滚的历史快照（Manifest 原文 + Caps 快照 + Checksum + ActorID + Note）。与 `PluginInstall` 的分工是「当前这一份」vs「历次装过什么」。

## 浏览记录 / 续读位置（2026-11-09）

- `topic_read.go` 的 `TopicReadState` 现在一行承载**三个事实、三条互不相干的写入路径**：`LastViewedAt`（被动打开，详情出口自动写）、`LastReadAt`（**可空**，只有显式「标记已读」写）、`LastContentID`（评论级续读游标）。把它们并成一列是这模块最容易出事的地方：被动浏览若顺手写了 `last_read_at`，「有新回复」角标与 `list_view=new`（「没读过」）筛选当场失真。
- **`LastReadAt` 可空是整套语义的支点**：NULL = 「看过但没标记读完」，该行不参与 read/unread/new 三档比较，`has_new` 与未读数只在读标记非空时才算。`TopicReadState` 本就在 AutoMigrate 里，`server/iris.go` 无需改动，两列自动补齐；存量行（升级前只有读标记、`last_viewed_at` 为 NULL）由 `COALESCE(last_viewed_at, last_read_at)` 排序兼容。
- `post.go` 的 `PostListItem` 增 `LastContentID` 与 `LastViewedAt` 两个字段：**后者只由「浏览记录」出口（`POST /history/list`）填充**，其它列表出口留空（`omitempty` 不出现），别把内部读状态当帖子属性往外带。
