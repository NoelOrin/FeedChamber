# App 装配层（`internal/app/`）

`app/server/internal/app` —— composition root 的视图层：把各域 handler 聚合成一个路由可用的结构，并守住域间依赖方向。

> 上级：[app/server/AGENTS.md](../../AGENTS.md) · 域规则：[openspec/specs/layered-architecture](../../../../openspec/specs/layered-architecture/spec.md)

## 职责

- `handler/handler.go` —— `Handler`（6 个域聚合体 + MCP 入口）与 `Deps`（6 个域 `Deps` + `HealthDeps`），`New()` 逐域装配。
- `handler/health.go` —— `/health` 探针（DB 池 / KV / 存储目录）。它不属于任何业务域，因此单独一个 `HealthDeps`。
- `importboundary_test.go` —— **架构门禁**：静态解析 import 图，断言域间单向（R1）、域内 service 不依赖 handler（R2）、任何 handler 不碰 repository/db（R3）。

## 文件

| 文件 | 说明 |
|------|------|
| `handler/handler.go` | 跨域聚合根；新增一个域只多一行字段，域内接线仍在该域 |
| `handler/health.go` | 系统探针，读基础设施句柄 |
| `importboundary_test.go` | 域依赖方向与层边界的唯一自动判据 |

## 约定

- `Handler` MUST 只做「把各域聚合体并起来」，MUST NOT 承载业务装配逻辑；域内接线归 `internal/<domain>/handler/handlers.go`。
- `Deps` MUST 分域成组。新增服务放进它所属域的 `Deps`，MUST NOT 往这个结构体塞第 40 个扁平字段。
- 装配顺序 MUST 保持 `config → db → AutoMigrate → seed → NATS/KV/EventBus → 共享服务 → container.New → Start → gateway/middleware deps → handler.New → router.Register → Listen`，由 `server/iris.go` 编排。

## 改这里要注意

- `importboundary_test.go` 会遍历整个 `app/server` 源码树。它报红时**不要放宽规则**：先判断是归属放错了、还是共享词汇该下沉到 `internal/model`。
- 域顺序 `core → identity → growth → engagement → content → ops` 是实测依赖图的拓扑序，改它等于改架构，须走 openspec 提案。
- `app` 的测试跑在 `app/server` 目录下、遍历根是 `../..`；换目录会让它静默扫不到文件（会退化成「零违规」的假绿）。

## 本文件何时更新

- 新增或删除一个域（`Deps` 与 `Handler` 的域字段变化）
- 边界规则（R1/R2/R3）或域顺序变化
