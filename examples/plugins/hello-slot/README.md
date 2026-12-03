# hello-slot — 示例插件

演示一个**能真正跑起来**的插件长什么样：订阅 `post.created`，给新帖打 `auto` 标签、
把计数写进插件自己的 KV，并在侧边栏插槽写一条文本。

## 它覆盖了什么

| 能力 | 用到的宿主 API | 为什么需要它 |
|------|----------------|--------------|
| `posts:write` | `api.posts.addTag` | 给帖子加标签 |
| `kv:read` / `kv:write` | `api.kv.get` / `api.kv.set` | 跨次调用记住计数；两个能力**互不蕴含** |
| `slots:write` | `api.slots.set` | 往壳层插槽写一条内容 |

## 怎么装

1. 把本目录放进站点的一个 git 仓库（来源必须是 `git`，见后台「插件 → 来源」）。
2. 后台登记来源 → 审批 → 在「安装」弹窗里粘贴本目录的 `plugin.json`。
3. 安装时会展示上面四项能力，确认后插件以子进程拉起。

## 怎么本地跑

```bash
cd examples/plugins/hello-slot
pnpm --filter @feedchamber/plugin-cli build   # 首次
node ../../../packages/plugin-cli/dist/index.js dev
```

mock 宿主会校验 manifest 与 capability，但宿主 API 返回固定假数据。

## 三条容易写错的地方

1. **失败不能崩进程**。宿主拒绝（例如能力没申请）会回一个错误帧；`call()` 会 reject。
   若不 catch，`post.created` 每次失败都让进程退出，站点会按 1s→2s→4s→8s→16s 重启，
   最终置 `crashed`。示例里对 KV 读取做了默认值兜底。
2. **坏帧跳过而不是断连**。插件自己 `console.log` 的输出也走 stdout，宿主会把它当坏行跳过；
   反过来插件侧遇到不认识的帧也必须跳过，不能因此退出。
3. **`cron.daily` 没有事件源**。它由站点的 ticker 直接触发，不要在事件总线里找它。
