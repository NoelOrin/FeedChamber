package container

import (
	"context"
	"sync"
	"testing"

	"feedchamber/internal/config"
	"feedchamber/internal/db"
	"feedchamber/internal/model"
	"feedchamber/internal/pkg/testnats"
	"feedchamber/internal/repository"
	"feedchamber/internal/service"

	"github.com/stretchr/testify/require"
)

// recordingSessionStore is a service.SessionStore double that remembers the
// instance the container was handed, so the reuse assertion is meaningful.
type recordingSessionStore struct {
	mu     sync.Mutex
	issues int
}

func (r *recordingSessionStore) Issue(_ context.Context, u *model.User, ip, ua string) (*model.UserSession, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.issues++
	return &model.UserSession{SessionID: "sid", UserUUID: u.ID}, nil
}

func (r *recordingSessionStore) Rotate(_ context.Context, old *model.UserSession) (*model.UserSession, error) {
	return &model.UserSession{SessionID: "rotated"}, nil
}

func (r *recordingSessionStore) Revoke(_ context.Context, _ string) error { return nil }
func (r *recordingSessionStore) RevokeAllForUser(_ context.Context, _ string) error {
	return nil
}

// RevokeOAuthTokensForUser 是封号/改密/登出-all 的连带吊销（OAuth 2.0 Provider
// 对外可用那批改动引入）。缺它时 container_test 直接编译失败——这正是接口
// 演进的正确反馈方式：新增方法必须让每个实现都表态。
func (r *recordingSessionStore) RevokeOAuthTokensForUser(_ context.Context, _ string) error {
	return nil
}

// TestNew_ReusesInjectedServices is the M-25 regression guard. container.New
// receives pre-built SpaceService and the session store (server/iris.go hands
// the SAME store instance to the gateway middleware). The container must keep
// those instances — not silently build new ones — so the handler layer and the
// auth layer share one revocation authority. This matters most for Sessions: a
// forked view would let a revoked credential pass at one layer but not the
// other.
func TestNew_ReusesInjectedServices(t *testing.T) {
	store, err := db.New(config.DBConfig{Type: "sqlite", DSN: ":memory:"})
	require.NoError(t, err)

	kv := testnats.NewKVStore(t, "container_test")
	bus := testnats.NewEventBus(t)

	permSvc := service.NewPermissionService(
		repository.NewPermissionRepository(store),
		repository.NewSpaceRolePermissionRepository(store),
		repository.NewGroupRepository(store),
		kv,
	)
	settingSvc := service.NewSettingService(repository.NewSettingRepository(store), kv)
	bannedSvc := service.NewBannedService(repository.NewBannedRepository(store), kv, db.NewTransactionManager(store))
	spaceSvc := service.NewSpaceService(
		repository.NewSpaceRepository(store),
		repository.NewPostRepository(store),
		db.NewTransactionManager(store),
		kv,
	)
	sessions := &recordingSessionStore{}

	c := New(Deps{
		Config:     config.Config{},
		Store:      store,
		KV:         kv,
		EventBus:   bus,
		Permission: permSvc,
		Setting:    settingSvc,
		Banned:     bannedSvc,
		Space:      spaceSvc,
		Sessions:   sessions,
	})

	require.True(t, c.SpaceSvc == spaceSvc,
		"container must reuse the injected SpaceService, not construct its own")
	require.True(t, service.SessionStore(sessions) == c.SessionSvc,
		"container must reuse the injected session store, not construct its own")
	require.NotNil(t, c.Tx, "one shared transaction manager must be built")
}

// TestContainerNewConstructsPluginHostWithoutSpawning 钉住「New 只构造、不起进程」。
//
// 这条约束很容易被破坏：把 plugin.NewHostWithOptions 换成「顺手拉起已安装插件」，
// container.New 就不再安全——它在测试里被调用几十次，每次都会 spawn 真进程。
func TestContainerNewConstructsPluginHostWithoutSpawning(t *testing.T) {
	store, err := db.New(config.DBConfig{Type: "sqlite", DSN: ":memory:"})
	require.NoError(t, err)
	kv := testnats.NewKVStore(t, "container_plugin_test")
	bus := testnats.NewEventBus(t)

	permSvc := service.NewPermissionService(
		repository.NewPermissionRepository(store),
		repository.NewSpaceRolePermissionRepository(store),
		repository.NewGroupRepository(store),
		kv,
	)
	settingSvc := service.NewSettingService(repository.NewSettingRepository(store), kv)
	bannedSvc := service.NewBannedService(repository.NewBannedRepository(store), kv, db.NewTransactionManager(store))
	spaceSvc := service.NewSpaceService(
		repository.NewSpaceRepository(store),
		repository.NewPostRepository(store),
		db.NewTransactionManager(store),
		kv,
	)

	c := New(Deps{
		Config:     config.Config{},
		Store:      store,
		KV:         kv,
		EventBus:   bus,
		Permission: permSvc,
		Setting:    settingSvc,
		Banned:     bannedSvc,
		Space:      spaceSvc,
		Sessions:   &recordingSessionStore{},
	})

	require.NotNil(t, c.PluginHost, "PluginHost 必须在 New 里构造出来")
	// 没有任何插件在跑：构造阶段不许 spawn。
	require.False(t, c.PluginHost.Running("anything"), "New 不得拉起任何插件进程")
}
