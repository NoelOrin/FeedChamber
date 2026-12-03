# 插件协议（钩子与宿主 API）

> 面向插件作者。机器可读版本由 `go run main.go plugin-contract` 导出到
> `packages/plugin-cli/contract.json`，`fbp init` / `fbp dev` / `fbp build`
> 都从它派生——本文与那份 JSON 冲突时，以 JSON 为准（它是代码生成的）。

## 进程形态

站点以 `node <插件目录>/<entry>` 拉起插件进程，工作目录是插件目录。
stdin/stdout 就是通道：**没有网络、没有端口、没有 WebSocket**。

| 事实 | 值 |
|------|-----|
| 帧格式 | 一行一个紧凑 JSON（NDJSON），`\n` 结尾 |
| 方向判定 | 有 `method` 是请求，没有 `method` 是响应 |
| 关联键 | `id`；插件自己分配的 id 建议从 1000000 起，避免与宿主区间重叠 |
| 错误 | `{"id":7,"error":{"message":"..."}}`，非空时调用方拿到的就是它 |
| 单帧上限 | 8MB（超长帧会让宿主的读循环结束并断开连接） |
| 坏帧 | 跳过，不断连——插件自己的 `console.log` 也走 stdout |

## 钩子

钩子是**语义名**，由核心预先定义，插件在 `plugin.json` 的 `hooks` 里声明后实现。
宿主调用时的 IPC 方法名是 `hook.<钩子名>`。

| 钩子 | 传输事件 | 何时触发 |
|------|----------|----------|
| `post.created` | `post.created` | 帖子发布成功之后 |
| `post.closed` | `post.closed` | 帖子被关闭/重新打开 |
| `comment.created` | `content.created` | 评论创建成功之后（传输层叫 content） |
| `user.registered` | `user.registered` | 注册成功（别名事件，恰好一次） |
| `user.followed` | `user.followed` | 关注成功 |
| `report.created` | `report.created` | 举报创建 |
| `moderation.decided` | `moderation.decided` | 审核结论落地 |
| `cron.daily` | （无） | 站点每日 ticker，首次启动后 2 分钟、之后每 24h |

三条硬性质：

1. **全部是异步钩子，在业务动作完成之后触发**。插件失败、超时（5s）或崩溃
   **不会**回滚已经完成的业务动作，也不该被当作事务的一部分。
2. **每次调用有独立超时，且不继承调用方的取消**。请求返回导致 ctx 取消时，
   钩子仍会跑完——「有时收到、有时收不到」不是正常现象，遇到请查插件自身耗时。
3. **未知钩子被丢弃而不报错**。核心新增钩子是常事，老插件不该因此装不上；
   反过来，未知 capability 会**报错**（见下）。

## 能力（capabilities）

能力决定插件能调用哪些宿主 API。未申请的能力在运行期会被拒绝
（`capability denied`），而不是静默返回空。

| 能力 | 覆盖的 API |
|------|-----------|
| `posts:write` | `api.posts.setStatus` `api.posts.addTag` |
| `comments:write` | `api.comments.setStatus` |
| `users:read` | `api.users.getLevel` `api.users.getEmail` |
| `notifications:send` | `api.notifications.send` |
| `kv:read` | `api.kv.get` |
| `kv:write` | `api.kv.set` |
| `slots:write` | `api.slots.set` `api.slots.delete` |

`kv:read` 与 `kv:write` **互不蕴含**：只写不读是合法组合。

## 宿主 API

方法名形如 `api.<域>.<动作>`。参数是 JSON 对象，未知字段被忽略，必填字段缺失会
报错并点名（按名排序，同一请求永远得到同一条文案）。

| 方法 | 能力 | 写 | 参数 |
|------|------|----|------|
| `api.posts.setStatus` | `posts:write` | ✓ | `post_id`, `status`(approved/pending/rejected/closed) |
| `api.posts.addTag` | `posts:write` | ✓ | `post_id`, `tag` |
| `api.comments.setStatus` | `comments:write` | ✓ | `comment_id`, `status` |
| `api.users.getLevel` | `users:read` |  | `user_id` → `{level}` |
| `api.users.getEmail` | `users:read` |  | `user_id` → `{email}` |
| `api.notifications.send` | `notifications:send` | ✓ | `user_id`, `title`, `body` |
| `api.kv.get` | `kv:read` |  | `key` → `{value}` |
| `api.kv.set` | `kv:write` | ✓ | `key`, `value`（可省略 = 空串） |
| `api.slots.set` | `slots:write` | ✓ | `slot`, `kind`, `props`, `sort` |
| `api.slots.delete` | `slots:write` | ✓ | `slot` |

每条方法的完整参数 JSON Schema 在 `contract.json` 的 `apis[].schema` 里，
由后端 `apiSpecs` 的 `params []Field` 生成——与运行期校验**同一份声明**。

### KV 命名空间

`api.kv.*` 的 `key` 由宿主强制加上 `plugin:<你的插件ID>:` 前缀，实现方拿到的已经是全键。
被拒绝的形态：`..` 路径段、空路径段、绝对路径、反斜杠、含 `:`、含空白或控制字符、
首尾空白、超过 200 字节、空 key。**不要**自己拼前缀——拼了会被当成逃逸而拒绝。

### 写类 API 的审计

每个写类 API 成功后，宿主会落一条审计记录（action / target / detail 由规格表声明）。
审计失败**不会**把已经生效的写操作翻成失败——插件重试会再执行一次写。

## 失败与重启

- 插件进程崩溃会被退避重启：1s → 2s → 4s → 8s → 16s，最多 5 次。
- 超过上限后状态置 `crashed`，不再重启，后台可以看到 `last_error`。
- **`process.exit(0)` 也算崩溃**：一个本该常驻的插件静默消失，比多重启几次更糟。
- 所以：**处理钩子时不要让异常冒到进程顶层**。宿主拒绝、网络抖动、参数缺失，
  都应该在 handler 内 catch 并返回 `{ok:false, reason}`。

## 本地开发

```bash
fbp init my-plugin        # 生成工程（钩子/能力清单来自 contract.json）
cd my-plugin
fbp dev                   # 校验 manifest + 启动 mock 宿主
fbp dev --hook post.created
fbp build                 # 再次校验后打包
```

mock 宿主与真宿主用同一个帧格式，并同样校验 manifest 与 capability；
差异只在**宿主 API 返回固定假数据**、不做鉴权。因此本地跑通不代表线上语义正确。

## 相关

- [插件安全边界](plugin-security.md)
- 后端实现：[internal/plugin/AGENTS.md](../../app/server/internal/plugin/AGENTS.md)
- 示例插件：[examples/plugins/hello-slot](../../examples/plugins/hello-slot/)
