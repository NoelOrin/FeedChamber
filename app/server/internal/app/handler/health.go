package handler

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"time"

	"feedchamber/internal/config"
	"feedchamber/internal/db"
	"feedchamber/internal/pkg/kvstore"

	"github.com/kataras/iris/v12"
)

// HealthDeps 是 /health 探针需要的基础设施句柄。
//
// 它不属于任何业务域：探针要确认的是进程依赖（DB 池、KV、存储目录）是否可用，
// 与"哪个域拥有它"无关，因此单列而不再塞进某个域的 Deps。
type HealthDeps struct {
	Store db.Store
	KV    kvstore.Store
	Cfg   config.Config
}

// Health 健康检查
// @Summary      健康检查
// @Description  检查 DB、KV Store、Storage 是否正常运行
// @Tags         系统
// @Accept       json
// @Produce      json
// @Success      200  {object}  object{db=string,kvstore=string,storage=string}
// @Failure      503  {object}  object{db=string,kvstore=string,storage=string}
// @Router       /health [get]
func (h *Handler) Health(ctx iris.Context) {
	results := map[string]string{}

	// ── DB ─────────────────────────────────────────────────────────
	dbCtx, dbCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer dbCancel()

	sqlStore := h.healthDeps.Store.SQL()
	if sqlStore == nil {
		results["db"] = "sql store not available"
	} else {
		gdb := sqlStore.DB()
		sqlDB, err := gdb.DB()
		if err != nil {
			results["db"] = fmt.Sprintf("get sql db: %s", err.Error())
		} else if err := sqlDB.PingContext(dbCtx); err != nil {
			results["db"] = fmt.Sprintf("db ping: %s", err.Error())
		} else {
			results["db"] = "ok"
			// Pool stats for monitoring (O-02)
			poolStats := h.healthDeps.Store.PoolStats()
			if poolStats != nil {
				results["db_pool_max_open"] = fmt.Sprintf("%d", poolStats.MaxOpenConnections)
				results["db_pool_open"] = fmt.Sprintf("%d", poolStats.OpenConnections)
				results["db_pool_in_use"] = fmt.Sprintf("%d", poolStats.InUse)
				results["db_pool_idle"] = fmt.Sprintf("%d", poolStats.Idle)
				results["db_pool_wait_count"] = fmt.Sprintf("%d", poolStats.WaitCount)
			}
		}
	}

	// ── KV Store ───────────────────────────────────────────────────
	kvCtx, kvCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer kvCancel()

	testKey := "_health_check"
	if err := h.healthDeps.KV.Set(kvCtx, testKey, "ok", 10*time.Second); err != nil {
		results["kvstore"] = fmt.Sprintf("kv set: %s", err.Error())
	} else if _, err := h.healthDeps.KV.Get(kvCtx, testKey); err != nil {
		results["kvstore"] = fmt.Sprintf("kv get: %s", err.Error())
	} else if err := h.healthDeps.KV.Delete(kvCtx, testKey); err != nil {
		results["kvstore"] = fmt.Sprintf("kv delete: %s", err.Error())
	} else {
		results["kvstore"] = "ok"
	}

	// ── Storage ────────────────────────────────────────────────────
	switch h.healthDeps.Cfg.Storage.Provider {
	case "", "local":
		dir := h.healthDeps.Cfg.Storage.LocalDir
		if dir == "" {
			dir = "uploads"
		}
		if _, err := os.Stat(dir); err != nil {
			results["storage"] = fmt.Sprintf("storage dir stat: %s", err.Error())
		} else {
			results["storage"] = "ok"
		}
	case "s3":
		if h.healthDeps.Cfg.Storage.Bucket == "" {
			results["storage"] = "s3 bucket not configured"
		} else {
			results["storage"] = "ok"
		}
	default:
		results["storage"] = fmt.Sprintf("unknown storage provider: %s", h.healthDeps.Cfg.Storage.Provider)
	}

	hasFailed := false
	for _, k := range []string{"db", "kvstore", "storage"} {
		if v, ok := results[k]; !ok || v != "ok" {
			hasFailed = true
			break
		}
	}

	if hasFailed {
		ctx.StatusCode(http.StatusServiceUnavailable)
	}
	ctx.JSON(results)
}
