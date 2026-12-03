# API Client 前端 API 共享包

Web 和 Dashboard 共同依赖，封装所有后端 API 调用。

## 结构

| 文件 | 说明 |
|------|------|
| client.ts | `authFetch` 封装：自动 Bearer token、401 自动刷新重试、默认超时 3s；`postLongRunning` 是 300s 预算的长任务入口（见下）。**401 只在「已登录但会话过期」（`master_auth=1` 且刷新失败）时才整页跳 `/login`**；匿名访客的 401（公开页上挂的 profile / 通知数等接口本就会 401）只清本地态并抛 `AuthError`，不跳转——否则 `post_auth_required=false` 的公开内容页一进来就被硬跳登录墙 |
| types.ts | 所有 API 响应类型定义（`User`, `PostListItem`, `ContentListItem`, `AdminStats`, `SearchResults`, `EntitySearchResult<T>` 等） |
| constants.ts | 类型化常量（`ErrorCode`, `PermissionCode`, `SettingKey`, `ModerationMode`, `RoleName`, `PostStatus`, `STATUS_FILTER_ALL`, `API_BASE_URL`）。`ModerationMode`（`off` / `async` / `external` / `manual`）与后端 `model.ModerationMode*` 一一对应，**默认 `async`** |
| services/auth.ts | 认证 API |
| services/post.ts | 帖子 API (含 listByIds 批量查询、setFeatured 精华、recordView 浏览/续读游标) |
| services/history.ts | 浏览记录 API（`POST /history/list` / `POST /history/{postId}/delete` / `POST /history/clear`） |
| services/content.ts | 评论 API |
| services/user.ts | 用户 API |
| services/admin.ts | 管理后台 API |
| services/trust.ts | XP / 等级后台 API（等级定义、XP 规则、连续签到阶梯、指标分解、人工调整） |

| services/tag.ts | 标签 API |
| services/like.ts | 点赞 API |
| services/favorite.ts | 收藏 API |
| services/follow.ts | 关注 API |
| services/upload.ts | 上传 API |
| services/notification.ts | 通知 API |
| services/report.ts | 举报 API |
| services/checkin.ts | 签到 API |
| services/announcement.ts | 公告 API |
| services/oauth.ts | OAuth API |
| services/space.ts | 版面 API |
| services/setting.ts | 设置 API |
| services/role.ts | 角色 API |
| services/permission.ts | 权限 API |

## 约定

- 写请求 `method: 'POST'` 且 URL 带显式动词后缀（`/spaces/create`、`/spaces/{id}/delete`）；只读查询用 `get`，且必须与后端方法一致（同一路径不留 GET/POST 双读入口）
- 响应类型固定 `Response<T>` 结构
- `post<T>(url, body?)` 泛型函数自动解包 `data` 字段
- `postPaginated<T>(url, body?)` 返回 `{ data: T; total: number }`（`data` 即 items 数组）

> 2026-10-29：项目更名为 Feed Chamber（Go module `feedchamber`、npm `@feedchamber/*`、镜像 `feedchamber-*`）。

## 常量（2026-10-30）

`SettingKey` 新增 `MCP_ENABLED` / `MCP_DISABLED_TOOLS` / `MCP_MAX_RESULT_BYTES`——它们与后台 `app/admin/settings/settingsConfig.ts` 的白名单必须成对维护：漏登记就没有任何 UI 能改到该设置。

## 请求超时可覆盖（2026-12-03）

`DEFAULT_TIMEOUT_MS` 仍是 3s，但 `post` / `request` 现在接受第三个参数 `RequestOptions`
（`timeoutMs`）。**同步执行长任务的端点必须走 `postLongRunning`（300s）**：
插件 `install` / `preview` / `rollback` 后端要跑 `git clone` + `npm install`（各 120s），
用默认 3s 预算会让前端必然先报 "Request timed out"，而后端其实还在装——用户看到失败、
刷新后插件又出现了。

单独开一个入口而不是给 `post` 传参：调用点必须一眼看出这条请求**不受**默认预算约束。

## 插件服务 v2（2026-11-05）

`services/plugin.ts` 已对齐后端 v2：`PluginSource` / `PluginInstall` / `PluginInstallInput` / `PluginUpdateInput` 类型 + `listSources` / `createSource` / `approveSource` / `rejectSource` / `install` / `uninstall` / `listInstalls`。`install` 入参是 `PluginInstallInput`（**不是** `Partial<Plugin>`）；`update` 只提交元数据，**不含 `enabled`**——启停唯一入口是 `setEnabled`（它同时驱动进程），见下「请求超时可覆盖」之后的一节。`PermissionCode` 新增 `PLUGIN_READ` / `PLUGIN_MANAGE`。

2026-11-05 追加三个端点：`preview(input: PluginInstallInput)` → `PluginPreview`（能力 / 依赖 / 钩子 / 来源地址 / `already_installed`，**不落库不起进程**）、`listVersions(pluginId)` → `PluginVersion[]`（body `{plugin_id}`，`note ∈ install|upgrade|rollback`）、`rollback(id, versionId)` → `null`（body `{version_id}`，后端停进程→重新拉取→重启）。三者都是 POST 且带动词后缀。

## 浏览记录 / 续读游标（2026-11-09）

- 新增 `services/history.ts` 的 `historyService`，`src/index.ts` 已导出。三条端点均为 POST + 动词后缀：`list({page,pageSize})` → `/history/list`、`delete(postId)` → `/history/{postId}/delete`（**幂等**）、`clear()` → `/history/clear`（**仅清自己**）。分页用规范 `page`/`pageSize`（不是旧的 `ListParams.page_size`）；actor 由后端从会话取，**不传 user id**。列表只含访问者当前仍可见的帖子（可见性在 SQL 里过滤）。
- `types.ts` 的 `PostListItem` 新增 `last_content_id?`（评论级续读游标）与 `last_viewed_at?: string | null`（被动浏览时间，区别于 `last_read_at` 的「读完」标记）。
- `services/post.ts` 新增 `recordView(id, lastContentId?)` → `POST /posts/{id}/view`，**务必与 `markRead` 区分**：`markRead` → `POST /posts/{id}/read` 表示「读完 / 标记已读」（驱动 `list_view=new` 等筛选），`recordView` 只表示「看过 / 读到哪条评论」并写续读游标，两者写入 `topic_read_states` 的不同列，不可互相替代。
