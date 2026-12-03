# 管理后台（`app/admin/`）

内嵌在主站里的 `/admin/**` 路由段。**不是独立应用**：与前台同一个构建、同一个 origin、同一套部署、同一套 shadcn 原语（antd / Pro Components 已全部移除）。

> 上级：[app/web/AGENTS.md](../AGENTS.md) · 路由总览：[app/AGENTS.md](../AGENTS.md) · 壳层组件：[components/admin](../../components/admin/AGENTS.md) · 准入逻辑：[lib/admin](../../lib/AGENTS.md)

实测规模：41 个路由文件（页面 + `layout.tsx` + `admin.css` + `error.tsx` + `not-found.tsx` + `[...rest]` 兜底）。

## 纯 CSR：服务端只吐骨架

`app/admin/layout.tsx` 只做两件服务端能做的事：声明 noindex 元信息、引入 `admin.css`。真正的判定与渲染全在客户端：

```
app/admin/layout.tsx          →  <AdminShell>（'use client'）
  └─ components/admin/admin-shell.tsx      准入 + 壳层 + 菜单
      └─ components/admin/admin-root.tsx   客户端挂载门（挂载前只渲 BootSplash）
```

**页面组件一律 `'use client'`。** 不要给后台页面加 `generateMetadata` 之外的 server 逻辑，也不要引入只在服务端可用的模块。

## 后台文字对比度校正（2026-11-11）

`admin.css` 里有一组**只对后台生效**的 token 覆盖（作用域 `body:has(.admin-surface)`）：

| token | 浅色 | 深色 | 原因 |
|-------|------|------|------|
| `--muted-foreground` | `#6f6b68 → #635e59` | `#909097 → #9a9aa1` | 白/灰面上 5.28/4.84，11–13px 小字偏紧 → 6.41/5.88 |
| `--info` | `#3b82f6 → #1d56cf` | 不变 | 白底 **3.68 不合格**、badge 文字 3.28 → 6.39/5.50 |
| `--brand-text` | 不变 | `#a859ff → #b878ff` | 深色 `--muted` 面 3.98、badge 主色 4.17 → 5.15/5.40 |

四条取值都保持原色相（同一支中性灰 / 同一个蓝、紫），**主站与前台像素不变**（主站 token 仍是 `packages/tokens/w3c-tokens.json`，改它才影响全站）。

两条容易踩的约束：

- **作用域必须是 `body:has(.admin-surface)`，不能写在 `.admin-surface` 上**。dialog / select / dropdown / popover 全部 portal 到 `<body>`，写在壳层上的变量进不去浮层，后台弹窗会退回旧色、与新值同屏混用。
- **渲染在壳层之外的页面要自己带 `admin-surface`**：`BootSplash`、`AccessDenied` 已在根节点补上；新增此类整页组件时同样处理，否则它是主站配色。

## 准入链（三道，顺序不可换）

| 道 | 位置 | 语义 |
|----|------|------|
| 1. 结构性私有 | `../proxy.ts` | `/admin` 不在 `PROTECTED` 里——未登录由第 2 道处理，**不要在 proxy 加** |
| 2. 进后台 | `lib/admin/auth/access.ts` | 拉 `/user/profile`（不信任 localStorage 的角色投影）→ 角色 ∈ `DASHBOARD_ROLES`（admin/moderator）或命中 `DASHBOARD_PERMISSION_CODES` 任一 → 放行。未登录跳 `/login?redirect=/admin/...`；已登录但无资格 → **原路返回**；无回跳目标才整页 403 |
| 3. 模块级 | `lib/admin/auth/route-access.ts` | 路径前缀 → `anyOf` 权限码（**数组语义是 anyOf**）。菜单过滤与壳层内 403 共用同一张表；页面内用 `useCan([...])` |

第 3 道只是 UX 门控（隐藏菜单、拦下必然 403 的页面）。**真正的安全边界在后端网关**（`app/server/internal/gateway/permission.go`）——权限码与那边 `/api/v1/**` 的映射对齐，取的是该页面主数据读接口所需的权限。

## 新增一个后台模块（四步，缺一步就出问题）

1. `app/web/app/admin/<route>/page.tsx` — 新建目录即新增 `/admin/<route>` 路由
2. `components/admin/layout/admin-shell.tsx` — 在 `menuItems` 里登记菜单项（`path` / `name` / `icon`）；详情页加 `hideInMenu: true`
3. `lib/admin/auth/route-access.ts` — 在 `ROUTE_PERMISSIONS` 登记权限码；**详情页必须排在列表页之前**（顺序即优先级，`/admin` 只做精确匹配）。`/admin/levels` 与 `/admin/xp-rules` 登记为 `level:manage`、`/admin/gates` 登记为 `gate:manage`（后端 `routes_trust.go` / `routes_gate.go` 同一门）
4. 取数用 `@feedchamber/api-client` 的 service + `useQuery`（key 取 `~/lib/query/keys.ts` 的 `qk`），表格用 `components/ui/data-table.tsx` 的 `DataTable`，详情用 `components/ui/descriptions.tsx`

> 注：根 `AGENTS.md` 曾写「菜单在 `components/admin/layout/pro-shell.tsx` 登记」——该文件不存在，实际是 `admin-shell.tsx` 的 `menuItems`。以本文件为准。

## 路由分组（菜单结构）

| 分组 | 路由 |
|------|------|
| 首页 | `/admin`（运营概览） |
| 论坛管理 | `/admin/banned`、`/admin/posts`（+`/detail?id=`）、`/admin/comments`（+`/detail?id=`）、`/admin/tags`、`/admin/trash` |
| 运营管理 | `/admin/announcements`、`/admin/reports`（+`/detail?id=`）、`/admin/moderation`（待审队列 + 顶部「文章审核模式」四选一卡片，写系统设置 `moderation_mode`，与「设置 → 内容」同一个 key）、`/admin/spaces`（含版面权限弹窗 + 可见性策略 public/login/level + min_level）、`/admin/search`（`hideInMenu`） |
| 用户与权限 | `/admin/users`（+`/detail?id=`，含「成长」页：XP / 等级 / 保级指标 / 指标分解 / 人工调整）、`/admin/invites`、`/admin/roles`（+`/detail?id=` 权限矩阵）、`/admin/groups`、`/admin/levels`（等级定义）、`/admin/xp-rules`（XP 规则 + 连续签到阶梯）、`/admin/gates`（门控规则 + 域默认动作 + 以用户试算） |
| 系统设置 | `/admin/api-keys`、`/admin/webhooks`、`/admin/backups`、`/admin/oauth-clients`、`/admin/plugins`、`/admin/security`、`/admin/sessions`、`/admin/settings?tab=`、`/admin/audit-logs` |
| 认证 | `/admin/first-change-password`（首改密在后台，登录复用主站 `/login`） |

`/admin/settings` 的 `?tab=` 是硬契约：`/admin/settings/dashboard` 重定向到 `?tab=dashboard`；Tab 定义与设置项清单在 `app/admin/settings/settingsConfig.ts`（`serviceTabs` / `SettingsGroup`）。

## 详情页的固定形状

详情页不是独立路由段，而是 `?id=` 查询参数（`/admin/posts/detail?id=`、`/admin/users/detail?id=` …）。原因：这些页面共享列表的权限码与菜单项，`hideInMenu: true` 让它们不进菜单，但 `route-access.ts` 仍要单独登记前缀。

## 复用优先

主题 / 语言 / 站点名 / 设置直接用主站的 `lib/theme.ts`、`lib/i18n.ts`、`lib/settings.ts`（`useTheme` / `useLocale` / `useSiteName`）。**后台不自留第二套 hook**；后台自研的只有权限相关（`lib/admin/auth/*` + `components/admin/access/*`）。

`proxy.ts` 会透传 `x-pathname`；根布局与 `generateMetadata` 检测到 `/admin/**` 时**跳过** spaces/tags 的外壳取数，`app/admin/admin.css` 只打进 `/admin` 的 CSS 分块，不污染前台。这条旁路是性能约定，新增后台页面不要绕过它。

## 改这里要注意

- 新增路由忘了登记 `route-access.ts` → 页面在壳层内被判 403；忘了登记菜单 → 用户找不到入口。**两处必须同时改。**
- 权限码写错不会编译报错（是字符串），对照 `packages/api-client/src/constants.ts` 的 `PermissionCode` 与后端 `initRouteMap`。
- 不要在页面里读 `window.location` 拼跳转：用 `lib/admin/navigation.ts` 的 `useNavigate` / `useLocation` / 查询参数 hook。
- 删除确认用 `components/ui/confirm-dialog.tsx` 的 `useConfirm`，不要 `window.confirm`。
- 后台页面不允许被搜索引擎索引：`admin/layout.tsx` 的 metadata 已声明 `robots: { index: false, follow: false }`，新增路由段不要覆盖它。
- **`DataTable` 的分页三处必须同时接线**：`page` 要有 setter（`const [page, setPage] = useState(1)`）、`queryFn` 要真的把 `{ page, page_size }` 传给 service、`pagination.onChange` 要指向 `setPage`。少任一处都会让分页条「显示总数但点不动、永远只有第一页」——`/admin/tags` 曾三处全错（`const [page]` 无 setter + `tagService.list()` 不带参 + `onChange: () => {}`），标签超 20 个后第 2 页永远取不到。**只把 `page` 放进 `queryKey` 不算修好**：key 变了但请求没变，只是白白多缓存一份同样的数据。
- **状态筛选的「全部状态」哨兵统一取 `@feedchamber/api-client` 的 `STATUS_FILTER_ALL`（`'__all__'`）**，不要在页面里各自定义 `const ALL`（`/admin/posts` 与 `/admin/reports` 共用）。后端只对 `report:manage` 持有者把该值当「不按状态过滤」，所以 **pending 帖只会出现在 `/admin/posts` 的「全部状态」下**——存量待审帖靠该列表操作列的「通过 / 拒绝」（`postService.setStatus` → `POST /posts/{id}/status`）救回，`/admin/posts` 因此是该状态唯一的运营入口。

## 本文件何时更新

- 新增/删除/改名后台路由
- 准入链（`DASHBOARD_ROLES` / `DASHBOARD_PERMISSION_CODES` / `ROUTE_PERMISSIONS`）语义变化
- 菜单结构或分组调整
- 后台壳层或挂载门机制变化

## 站点自定义后台（2026-10-30）

- **主题覆盖页**（`customize/theme`）：草稿只在该 query `isSuccess` 时同步（依赖 `dataUpdatedAt`）；`data = []` 默认值 + `[data]` 依赖会导致 pending/error 期无限渲染。行内删除必须调用 `deleteThemeToken`——`tokens/set` 只按 token 名 upsert，「从草稿里删掉」不等于服务端删除。清空全部走 `useConfirm`。
- **自定义页**（`customize/pages`）：服务端分页（`pagination` + `total`），不再固定 `pageSize:100` 丢弃 total。
- **片段页**（`customize/snippets`）：高风险提示条按列表数据判定（`data.some(...)`），不是弹窗表单状态；kind=html 时注入位置固定展示 body_end 且禁用选择。
- **首页模块页**（`customize/home`）：html 模块的 config 形如 `{"html":"<div>…</div>"}`，占位符必须给 JSON，否则照提示填会稳定 400。
- **设置页**：`settingsConfig.ts` 是声明式白名单，新增设置 key（如 `mcp_enabled` / `mcp_disabled_tools` / `mcp_max_result_bytes`）必须同时登记到这里，否则后台根本改不到。
  邮件服务组末尾的「邮件发送自测」面板由 `footer: 'email-test'` 声明，页面按标识渲染 `modules/email-test-panel.tsx`（不是硬编码在设置组里）。后端 `POST /admin/settings/email/test` 投递失败回 **HTTP 200 + `ok=false`**，所以面板必须按 `report.ok` 分流提示，**不能靠 catch 判断成败**。该面板用「已保存」的配置发信——改完配置不点保存直接测，测的是旧配置（文案已提示）。

## 列表页的错误态（2026-10-30）

`customize/{nav,home,snippets}`、`mcp-servers`、`mcp` 等列表页统一：`const query = useQuery(...)` + `data = query.data ?? []` + `isError` 分支（`Alert variant="destructive"` 显示 `query.error.message`）。不要用 `const { data = [] } = useQuery()`：解构默认值在 pending/error 期每次渲染都是新数组，若再喂给 `useEffect` 依赖就是无限渲染（`customize/theme` 曾如此）。

列表里的 `enabled` 只表达「启停」，不要套 `AppliedBadge`——列表接口没有 `applied` 字段，那是**写入结果**的语义，由保存回调的 toast 呈现（`applied=false` 时必须说明「已保存为草稿」及 `reason`）。

## 插件管理页（`plugins/`，2026-11-05，2026-12-03 修订）

**列表新增「能力 / 钩子」列**：`plugins.capabilities` / `plugins.hooks` 是安装时批准的
快照，装完之后必须还能查到——此前它们只在安装前的预览弹窗里出现，装完就消失，管理员
无法回答「这个插件到底拿到了哪些权限」。列里用 `parseStringList` 解 JSON 数组字符串。

**运行状态 15s 轮询**：状态由**进程侧驱动**（supervisor 回调落库），前端没有任何写操作
能触发失效。没有轮询的话，插件崩溃后状态列会永远停在打开页面那一帧。

**`Update` 不再携带 `enabled`**：启停唯一入口是 Switch → `setEnabled`（它同时驱动进程）。
元数据表单混入 `enabled` 会出现「库里已禁用、进程还在跑」，而漏传字段的客户端还会用
Go 零值把插件静默禁用。

**卸载确认文案已更新**：现在会删掉插件配置、安装记录、版本历史**以及磁盘上的插件目录**。


`/admin/plugins` 已按后端 v2 契约重做（此前是 v1 声明式元数据 CRUD，`install` 请求体与后端 `PluginInstallInput` 完全不匹配、点一次必失败）：

- **安装**走 `pluginService.install({plugin_id, source_id, manifest, dir?})`：来源下拉只列 `status=approved` 的（pending/rejected 禁用并标注），manifest 是 `plugin.json` 原文 textarea。
- **来源审批**同页：列表 + 新建 + 批准/拒绝（`sources/*`）。没有来源 UI 时管理员根本无法装任何 v2 插件。
- **运行状态**由 `pluginService.listInstalls()` 与 `list()` 按 `plugin_id` 合并展示（status badge / restarts / last_error）——**不要**再调单插件详情端点（`/{id}` 会被网关前缀判成 `plugin:manage`，只读详情权限错配）。
- **卸载**调 `pluginService.uninstall(id)`：后端停进程 → 删 `plugins` / `plugin_installs` / `plugin_versions` → **删磁盘目录**。文案必须说明「含磁盘目录」，因为不删目录的话 `Fetch` 会拒绝非空目录，同一 ID 从此再也装不回来。
- **编辑不传 `enabled`**：启停唯一入口是 Switch → `setEnabled`（它同时驱动进程）。`UpdateAs` 刻意不写这一列——混进元数据表单会出现「库里已禁用、进程还在跑」。
- 三个 query（list / sources / installs）各自 `isError` → `Alert variant="destructive"`，遵循「列表页的错误态（2026-10-30）」。

权限：`plugin:read` 为读级码（`route-access.ts` 的 `/admin/plugins` 为 `anyOf: ['plugin:read','plugin:manage']`），写操作由后端网关把守。

### 预览 / 版本回滚（2026-11-05）

- **安装前预览**：安装弹窗的「预览」按钮调 `pluginService.preview(PluginInstallInput)` → `PluginPreview`（`capabilities` / `dependencies` / `hooks` / `source_url` / `already_installed`）。后端**不落库、不起进程**，所以预览绝不能顺带调 `install`；真正写入只有「确认安装」按钮（`type="submit"` → `install`）。`already_installed` 为 true 时显式提示「将升级已安装插件」。表单任一字段变动即作废旧预览（`installForm.watch` 订阅里清空）。
- **版本历史**：列表操作列「版本」打开弹窗，`pluginService.listVersions(id)`（`qk.admin.plugins.versions(id)`，`enabled: versionTarget !== null` 门控，关闭弹窗即停发）。每行展示 version / note badge（install 安装、upgrade 升级、rollback 回滚）/ actor_id / created_at（`formatTime`）/ checksum 前 12 位，并给出「回滚到此版本」→ `useConfirm`（danger，文案写明**停进程 → 重新拉取代码 → 重启，期间不可用**）→ `pluginService.rollback(id, versionId)`。
- 版本查询自身 `isError` → `Alert variant="destructive"`，与其余三个 query 一致。
