# Server 应用启动

`Start(env)` 是整个应用的启动主流程。

## 启动顺序

1. 加载 Config
2. 创建 DB Store (SQL)
3. AutoMigrate（注册所有模型；2026-12-03 新增 `OAuthGrant`——OAuth 2.0 Provider 的
   (user, client) 授权记忆，缺表时 authorize 查 grant 会 500）
4. Seed 种子数据（角色/权限/管理员/设置/元标记）
5. 构造 PermissionService + SettingService + BannedService + SpaceService
6. 构造 Container → Handler → Router
7. 注册 Swagger
8. 启动 HTTP Server

## 关键设计

- `seed.go` — 种子数据逻辑：角色、权限、管理员、设置、邮箱模板
- `migrate.go` — 存量库一次性升级：`migrateTrustData`（等级数值化 / `total_xp` 回填）、`migrateSpaceVisibility`（`auth_required` → `visibility`）、`migrateModerationMode`（旧 `post_approval` 布尔 → `moderation_mode`，缺行时 `true`→`manual`、其余→`async`；**必须在 `syncDefaultSettings` 之前**，否则默认值会先补成 async）
- `seed_spaces.go` — 基础版面（8 个一级版面，按 slug 幂等补齐，不覆盖管理员改动）
- `seed_tags.go` — 基础标签库（28 个常用标签，按 name 幂等补齐）
- 版面/标签 seed 在**所有环境**执行，门控为 `!alreadySeeded || 对应表为空`（首次启动补齐、表清空可恢复、被删数据不复活）
- `reseedPostsAndContents` 仅在 `env == Dev` 时执行（H-01 门控），会给 mock 帖子挂标签并重算版面 `post_count`
- 权限 seed 幂等：`alreadySeeded` 元标记 + `roleMappingsEmpty` 双重门控（R-04 修复）
- 存储 Provider 在启动时通过 `pkg.BuildStorageConfig()` 按 settings 表 → env → 默认构建（H-04 修复）
- 启动 KV Store Pub/Sub subscriber 用于多实例权限缓存同步（R-07）

## 文件

| 文件 | 说明 |
|------|------|
| iris.go | `Start(env)` 主流程 |
| seed.go | 种子数据（角色、权限、管理员、设置、内容） |
| seed_spaces.go | 基础版面定义与幂等补齐（`ensureSeedSpaces`） |
| seed_tags.go | 基础标签定义与幂等补齐（`ensureSeedTags`） |

> 2026-10-29：项目更名为 Feed Chamber（Go module `feedchamber`、npm `@feedchamber/*`、镜像 `feedchamber-*`）。

## MCP 装配（2026-10-30）

`buildMCP` 的 settings 参数类型是 `service.SettingService`（不只是 `pkg.SettingReader`）：工具启停要落库到 `mcp_disabled_tools`，读写必须走同一个服务。`mcpToolStateStore` 是 `mcp.ToolStateStore` 的适配器，注入给 `mcp.Handler.SetToolStateStore`。

## 权限补齐的持久化（2026-10-30）

`seedPermissions` 不再「每次启动把默认映射里缺的都补回」——那会让管理员撤销的默认权限在重启后静默复活。改为：meta key `seeded_role_permission_codes` 记录已应用过的权限码，只补首次出现的新码；首启把默认码全部写入该标记。纯函数在 `service.RolePermissionTopUp` / `MergeAppliedCodes` / `ParseAppliedCodes`，测试钉住「撤销不复活」。

## 插件版本表迁移（2026-11-05）

`AutoMigrate` 追加 `&model.PluginVersion{}`（插件安装/升级/回滚历史）。
