# Domain `core`

`app/server/internal/core` —— 领域骨架中的 **core** 域。域内按 `service/` 与 `handler/` 分层。

> 上级：[app/server/AGENTS.md](../../AGENTS.md) · 域规则：[openspec/specs/layered-architecture](../../../../openspec/specs/layered-architecture/spec.md)

## 职责

被所有域依赖的共享服务：设置读写、权限判定与 seed、会话接口形状、邮件、审计日志、出站 MCP 客户端。它 MUST NOT 依赖任何业务域。

## 文件

| 位置 | 内容 |
|------|------|
| `service/` | 14 个生产文件：业务逻辑，返回 `*pkg.AppError` |
| `handler/` | 5 个生产文件：HTTP 层，含 `deps.go`（本域依赖清单）与 `handlers.go`（本域聚合） |

## 约定

- **域间单向**：本域可以 import 序号更低的域，反向禁止。顺序为 `core → identity → growth → engagement → content → ops`。
- **跨域只走 Service 接口**：MUST NOT 直接持有别的域的 repository。
- **handler 不碰数据访问**：本域 `handler/` MUST NOT import `internal/repository` 或 `internal/db`（`/health` 探针的基础设施句柄除外，它读 `db.Store` 而非 repository）。
- **本域依赖显式列出**：`handler/deps.go` 只放本域 handler 真正用到的服务，由 `server/wiring.go` 逐域填入。
- **共享 Vocabulary 走 model**：跨域共用的纯数据类型与常量（如 `model.DarkZoneSlug`、`model.SitemapEntry`）放 `internal/model`，不要为省一个 import 在域间制造反向依赖。

## 改这里要注意

- 上述规则由 `internal/app/importboundary_test.go` 强制执行，违规会让 `go test ./internal/app/` 失败并报出「文件 → 被禁包 → 规则名」。**不要为了让它变绿而放宽规则**——规则红说明依赖方向错了，改归属或把共享词汇下沉到 `model`。
- 域间 helper 跨包后必须导出。历史上 `displayNameOf`、`gateInputForUser` 就是因为留在未导出状态而在拆域时被编译器点名。
- 新增模块前先读 [module-conventions](../../../../openspec/specs/module-conventions/spec.md) 的「模块归属域」：归属由实测依赖图决定，不是按文件名直觉分类。

## 本文件何时更新

- 本域的模块清单发生增删
- 本域的域间依赖发生变化（新增一个跨域接口依赖）
