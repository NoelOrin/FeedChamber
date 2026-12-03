# Server 应用启动

`Start(env)` 是整个应用的启动主流程。

## 文件

| 文件 | 说明 |
|------|------|
| main.go | 入口，chdir 到自身目录后调用 cmd.RootCmd.Execute()；含 swag 注解 |
| cmd/root.go | Cobra 根命令，持久标志 `-e/--env`（子命令：`backup` / `import-discourse` / `recompute-xp`） |
| server/iris.go | `Start(env)` — 应用启动主流程 |
| server/seed.go | mock 数据、默认配置、审核配置、重灌帖子（**权限/角色 seed 不在这里**，见下表 `iris.go`） |
| server/migrate.go | 存量库升级：`migrateTrustData`（等级数值化 / `total_xp` 回填）+ `seedTrustDefaults`（XP 规则 / 等级 / 连续签到阶梯） |
| db/migrations/*.sql | 手写迁移/清理脚本，**没有自动执行器**（与 AutoMigrate 并存）：由人按需手动跑。每个脚本自带「背景 / 是否可选 / 幂等性 / 兼容性」四段注释，见 `cleanup_space_watches.sql` |

## 领域骨架（2026-11-09 起）

业务代码按**领域**分目录，域内再按 `service/` 与 `handler/` 分层。域间单向依赖，顺序为：

```
core → identity → growth → engagement → content → ops
```

| 域 | 目录 | 职责 |
|----|------|------|
| core | `internal/core/` | 设置、权限、会话接口形状、邮件、审计、出站 MCP 客户端。不依赖任何业务域 |
| identity | `internal/identity/` | 注册登录、MFA、用户、角色、用户组、邀请、禁言、OAuth 消费方 |
| growth | `internal/growth/` | XP/等级、门控规则、版面可见性、签到、徽章、排行榜 |
| engagement | `internal/engagement/` | 点赞、收藏、关注、订阅、拉黑、通知、私信、举报 |
| content | `internal/content/` | 帖子、评论、标签、版面、草稿、修订、审核、@提及 |
| ops | `internal/ops/` | 后台管理、公告、备份、Webhook、插件、动议、自定义、主题、上传、跨域读模型 |
| app | `internal/app/` | 装配：6 个域聚合体 + `/health` + import 边界门禁 |

`internal/model` 与 `internal/repository` 是**共享内核**，保持扁平，不按域拆分：`User`/`Post` 被几乎每个域引用，拆它们只会制造反向依赖。

域间方向、`service` 不依赖 `handler`、`handler` 不碰 repository——三条都由 `internal/app/importboundary_test.go` 强制执行。

## 启动顺序

1. 加载 Config
2. 创建 DB Store (SQL)
3. AutoMigrate（注册所有模型）
4. `migrateTrustData` + `migrateSpaceVisibility`（存量库：`trust_level` 字符串 → 数值、`total_points` → `total_xp`、`auth_required` → `visibility`；删除死列 `users.reputation` / `spaces.post_count`。必须早于任何读取 `users` 的种子步骤）
5. Seed 种子数据（角色/权限/管理员/设置/元标记）；`seedTrustDefaults` / `seedGateDefaults` 只在对应配置表为空时写入
6. 构造 PermissionService + SettingService + BannedService + SpaceService
7. 构造 Container → Handler（`wiring.go` 逐域装配）→ Router
8. 注册 Swagger（另在 `iris.New()` 后配置 `iris.WithFireMethodNotAllowed` + `middleware.RegisterNotFoundHandlers(app)`：404/405 统一信封）
9. 启动 HTTP Server

## 关键设计

- `seed.go` — mock 数据、默认配置、审核配置、重灌帖子
- **权限/角色/设置的 seed 落点**（2026-11-11 纠错）：权限码 → `internal/model/permission.go` 的 `DefaultPermissions` + `internal/gateway/permission.go` 的 `initRouteMap`；角色与权限行 → `server/iris.go` 的 `seedRoles` / `seedPermissions`；系统设置 → `model.DefaultSettings`。改权限码时改 `seed.go` 不会生效。
- `reseedPostsAndContents` 仅在 `env == Dev` 时执行（H-01 门控）
- 权限 seed 幂等：`alreadySeeded` 元标记 + `roleMappingsEmpty` 双重门控（R-04 修复）
- 存储 Provider 在启动时通过 `pkg.BuildStorageConfig()` 按 settings 表 → env → 默认构建（H-04 修复）
- 启动 KV Store Pub/Sub subscriber 用于多实例权限缓存同步（R-07）

> 2026-10-29：项目更名为 Feed Chamber（Go module `feedchamber`、npm `@feedchamber/*`、镜像 `feedchamber-*`）。
