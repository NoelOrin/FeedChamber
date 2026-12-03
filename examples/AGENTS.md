# 示例插件（`examples/plugins/`）

可运行的第三方插件样例，**不是脚手架模板**（模板由 `fbp init` 生成）。

> 上级：[根 AGENTS.md](../AGENTS.md) · 协议：[docs/design/plugin-hooks.md](../docs/design/plugin-hooks.md) · 安全边界：[docs/design/plugin-security.md](../docs/design/plugin-security.md) · CLI：[packages/plugin-cli](../packages/plugin-cli/AGENTS.md)

## 现有样例

| 目录 | 覆盖的能力 | 演示什么 |
|------|-----------|----------|
| `hello-slot/` | `posts:write` `kv:read` `kv:write` `slots:write` | `post.created` → 打标签 → KV 计数 → 写侧边栏插槽；`cron.daily` 无事件源 |

## 为什么放在仓库里

插件的**协议契约**（钩子名、能力名、宿主 API 参数）此前只有三处手抄副本：后端白名单、
`fbp init` 模板、作者文档。样例是第四份——如果它也靠手抄，会第一个腐烂。

因此这里的原则是：**样例必须能被机器验证**。当前验证手段：

- `plugin.json` 的 `hooks` / `capabilities` 必须全部出现在 `packages/plugin-cli/contract.json` 里
  （契约由后端导出，见 `make plugin-contract`）；
- `index.js` 必须能过 `node --check`；
- 整个目录必须过 `pnpm exec biome check`。

## 新增样例时

1. 只声明**契约里存在**的钩子与能力（未知能力会被站点拒收，未知钩子会被静默丢弃）；
2. 钩子处理函数必须 catch 异常——未捕获的异常会让子进程退出并进入 1s→2s→4s 退避重启，
   最终置 `crashed`，症状是「插件莫名不再工作」；
3. 写一份 README 说明它演示哪条链路、怎么装、怎么本地跑；
4. 不要引入 npm 依赖：依赖会走站点安装期的 `npm install`，把样例变成供应链演示不是它的目的。
