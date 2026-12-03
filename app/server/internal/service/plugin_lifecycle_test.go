package service_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"feedchamber/internal/db"
	"feedchamber/internal/model"
	"feedchamber/internal/plugin"
	"feedchamber/internal/service"

	"github.com/stretchr/testify/require"
)

// 本文件钉住「后台管理动作必须真正驱动子进程运行时」这条最小闭环。
//
// 背景：Install / SetEnabled / Delete / Uninstall 此前只写库，Host 永远不知道
// 管理员做了什么——装完状态停在 installed（恢复逻辑只认 running），启停只翻
// 一个没人读的 enabled 列，删除留下 plugin_installs 孤儿。fakeRuntime 用一个
// 计数器把「有没有真的调用宿主」变成可断言的行为。

// fakePluginRuntime 只实现 PluginRuntime 的窄接口，不拉起任何真实进程。
//
// managed 与 running 刻意分开：真实宿主在「崩溃后退避等待重启」这段窗口里
// 就是 running=false、managed=true，而两个 P0 缺陷（卸载后进程复活、
// 启用时撞「已在运行」）都只在这个窗口出现。用一个 bool 表示两种语义的
// 假实现无法复现它们。
type fakePluginRuntime struct {
	started   []string
	stopped   []string
	running   map[string]bool
	managed   map[string]bool
	startDirs []string
	failStart error
}

func (f *fakePluginRuntime) StartPlugin(id, dir string, _ *plugin.Manifest, _ plugin.CapabilitySet) error {
	if f.failStart != nil {
		return f.failStart
	}
	if f.running == nil {
		f.running = map[string]bool{}
		f.managed = map[string]bool{}
	}
	if f.managed[id] {
		return errors.New("plugin: " + id + " 已在运行")
	}
	f.started = append(f.started, id)
	f.startDirs = append(f.startDirs, dir)
	f.running[id] = true
	f.managed[id] = true
	return nil
}

func (f *fakePluginRuntime) StopPlugin(id string) error {
	f.stopped = append(f.stopped, id)
	if f.running == nil {
		f.running = map[string]bool{}
		f.managed = map[string]bool{}
	}
	f.running[id] = false
	f.managed[id] = false
	return nil
}

func (f *fakePluginRuntime) Running(id string) bool {
	return f.running[id]
}

func (f *fakePluginRuntime) Managed(id string) bool {
	return f.managed[id]
}

// crash 模拟「进程崩了、supervisor 仍在退避重启」的窗口：running 变 false，
// managed 保持 true。宿主此时既不能 Start（会撞占位）也不该被当成已停止。
func (f *fakePluginRuntime) crash(id string) {
	if f.running == nil {
		return
	}
	f.running[id] = false
}

// managedPlugin 铺好一条已审批来源 + 已登记插件，返回 service、fake runtime 与 db.Store。
func managedPlugin(t *testing.T) (service.PluginService, *fakePluginRuntime, db.Store) {
	t.Helper()
	svc, store := newPluginTestSvc(t)
	rt := &fakePluginRuntime{}
	svc.SetRuntime(rt)
	ctx := context.Background()
	src, err := svc.CreateSource(ctx, "test", "git", "https://example.com/x.git", "admin")
	require.NoError(t, err)
	require.NoError(t, svc.ApproveSource(ctx, src.ID, "admin2"))
	_, err = svc.Install(ctx, service.PluginInstallInput{
		PluginID: "analytics", SourceID: src.ID, Manifest: validManifestJSON,
	})
	require.NoError(t, err)
	return svc, rt, store
}

// 安装成功后必须真的拉起插件，且落库状态推进到 running（重启恢复只认 running）。
func TestInstallStartsRuntimeAndMarksRunning(t *testing.T) {
	svc, rt, store := managedPlugin(t)
	_ = svc

	require.Equal(t, []string{"analytics"}, rt.started, "Install 必须调用 StartPlugin")

	var inst model.PluginInstall
	require.NoError(t, store.SQL().DB().Where("plugin_id = ?", "analytics").First(&inst).Error)
	require.Equal(t, model.PluginStatusRunning, inst.Status,
		"安装落库状态必须是 running，否则 ListResumable 永远捞不到它")
}

// 禁用必须停进程，启用必须重新拉起（用落库的 manifest/caps 快照复原）。
func TestSetEnabledDrivesRuntime(t *testing.T) {
	svc, rt, store := managedPlugin(t)
	ctx := context.Background()

	require.NoError(t, svc.SetEnabled(ctx, "analytics", false))
	require.Equal(t, []string{"analytics"}, rt.stopped, "禁用必须 StopPlugin")

	require.NoError(t, svc.SetEnabled(ctx, "analytics", true))
	require.Equal(t, []string{"analytics", "analytics"}, rt.started, "启用必须重新 StartPlugin")

	var inst model.PluginInstall
	require.NoError(t, store.SQL().DB().Where("plugin_id = ?", "analytics").First(&inst).Error)
	require.Equal(t, model.PluginStatusRunning, inst.Status)
}

// 卸载必须停进程并清掉两张表，不能留下孤儿安装记录。
func TestUninstallStopsRuntimeAndCleansBothTables(t *testing.T) {
	svc, rt, store := managedPlugin(t)
	ctx := context.Background()

	require.NoError(t, svc.Uninstall(ctx, "analytics"))
	require.Equal(t, []string{"analytics"}, rt.stopped, "卸载必须 StopPlugin")

	var plugins []model.Plugin
	var installs []model.PluginInstall
	require.NoError(t, store.SQL().DB().Find(&plugins).Error)
	require.NoError(t, store.SQL().DB().Find(&installs).Error)
	require.Empty(t, plugins)
	require.Empty(t, installs, "卸载必须删掉 plugin_installs 行")
}

// 后台的「删除」按钮走 Delete；它也必须是完整卸载（停进程 + 双表清理）。
func TestDeleteStopsRuntimeAndCleansBothTables(t *testing.T) {
	svc, rt, store := managedPlugin(t)
	ctx := context.Background()

	require.NoError(t, svc.Delete(ctx, "analytics"))
	require.Equal(t, []string{"analytics"}, rt.stopped, "Delete 必须 StopPlugin")

	var installs []model.PluginInstall
	require.NoError(t, store.SQL().DB().Find(&installs).Error)
	require.Empty(t, installs, "Delete 不能留下 plugin_installs 孤儿")
}

// 宿主拉起失败时不能留下「装了但跑不起来」的半安装状态。
func TestInstallRollsBackWhenRuntimeFails(t *testing.T) {
	svc, store := newPluginTestSvc(t)
	rt := &fakePluginRuntime{failStart: errors.New("node not found")}
	svc.SetRuntime(rt)
	ctx := context.Background()
	src, err := svc.CreateSource(ctx, "test", "git", "https://example.com/x.git", "admin")
	require.NoError(t, err)
	require.NoError(t, svc.ApproveSource(ctx, src.ID, "admin2"))

	_, err = svc.Install(ctx, service.PluginInstallInput{
		PluginID: "analytics", SourceID: src.ID, Manifest: validManifestJSON,
	})
	require.Error(t, err)

	var plugins []model.Plugin
	var installs []model.PluginInstall
	require.NoError(t, store.SQL().DB().Find(&plugins).Error)
	require.NoError(t, store.SQL().DB().Find(&installs).Error)
	require.Empty(t, plugins, "启动失败必须回滚 plugins 行")
	require.Empty(t, installs, "启动失败必须回滚 plugin_installs 行")
}

// 未接 runtime 时（如纯元数据查询场景）保持原行为，不 panic。
func TestServiceWorksWithoutRuntime(t *testing.T) {
	svc, store := newPluginTestSvc(t)
	ctx := context.Background()
	src, err := svc.CreateSource(ctx, "test", "git", "https://example.com/x.git", "admin")
	require.NoError(t, err)
	require.NoError(t, svc.ApproveSource(ctx, src.ID, "admin2"))
	_, err = svc.Install(ctx, service.PluginInstallInput{
		PluginID: "analytics", SourceID: src.ID, Manifest: validManifestJSON,
	})
	require.NoError(t, err)

	var inst model.PluginInstall
	require.NoError(t, store.SQL().DB().Where("plugin_id = ?", "analytics").First(&inst).Error)
	require.Equal(t, model.PluginStatusInstalled, inst.Status,
		"没有 runtime 时不该虚报 running；登记仍成功，由后续接线补拉起")
}

// 元数据编辑（Update）不得改动 enabled：启停只能走 SetEnabled，否则会
// 出现「库里的 enabled 变了、进程还在跑」的不一致，而且漏传字段的客户端
// 会把插件静默禁用（Go 零值 false）。
func TestUpdateDoesNotChangeEnabled(t *testing.T) {
	svc, rt, store := managedPlugin(t)
	ctx := context.Background()

	// 初始：装好即启用、进程 running。
	var before model.Plugin
	require.NoError(t, store.SQL().DB().Where("id = ?", "analytics").First(&before).Error)
	require.True(t, before.Enabled)

	// 一次不带 enabled 的元数据编辑（零值 false）：不得把插件静默禁用。
	require.NoError(t, svc.Update(ctx, service.PluginInput{ID: "analytics", Name: "Renamed"}))

	var row model.Plugin
	require.NoError(t, store.SQL().DB().Where("id = ?", "analytics").First(&row).Error)
	require.Equal(t, "Renamed", row.Name)
	require.True(t, row.Enabled, "Update 不得因零值把已启用的插件静默禁用")
	require.Equal(t, 0, len(rt.stopped), "Update 不得停止进程")
}

// 管理动作的审计必须记录**真实操作人**，而不是写死 "system"：事后追责与
// 「谁在什么时候装了什么」的查询都依赖 actor_id。
func TestAdminActionsAuditRealActor(t *testing.T) {
	svc, _, store := managedPlugin(t)
	ctx := context.Background()
	src, err := svc.CreateSource(ctx, "s2", "git", "https://example.com/y.git", "admin")
	require.NoError(t, err)
	require.NoError(t, svc.ApproveSource(ctx, src.ID, "admin"))

	_, err = svc.InstallAs(ctx, service.PluginInstallInput{
		PluginID: "analytics2", SourceID: src.ID, Manifest: validManifestJSON,
	}, "alice")
	require.NoError(t, err)
	require.NoError(t, svc.SetEnabledAs(ctx, "analytics2", false, "bob"))
	require.NoError(t, svc.UninstallAs(ctx, "analytics2", "carol"))

	var logs []model.AuditLog
	require.NoError(t, store.SQL().DB().Where("action IN ?", []string{
		"plugin.install", "plugin.uninstall",
	}).Order("created_at").Find(&logs).Error)

	actors := map[string]string{}
	for _, l := range logs {
		actors[l.Action+":"+l.Target] = l.ActorID
	}
	require.Equal(t, "alice", actors["plugin.install:analytics2"], "安装审计必须记真实操作人")
	require.Equal(t, "carol", actors["plugin.uninstall:analytics2"], "卸载审计必须记真实操作人")
}

// 每次安装/升级都要留下历史快照，回滚才能从历史里取。
func TestInstallRecordsVersionHistory(t *testing.T) {
	svc, _, _ := managedPlugin(t)
	ctx := context.Background()

	versions, err := svc.ListVersions(ctx, "analytics")
	require.NoError(t, err)
	require.Len(t, versions, 1, "首次安装应留下一条历史")
	require.Equal(t, "install", versions[0].Note)
	require.Equal(t, "1.0.0", versions[0].Version)
	require.NotEmpty(t, versions[0].Manifest)
	require.Equal(t, "system", versions[0].ActorID)
}

// 升级（同 ID 再装）追加历史并标记为 upgrade。
func TestReinstallMarksUpgrade(t *testing.T) {
	svc, _, _ := managedPlugin(t)
	ctx := context.Background()

	src, err := svc.CreateSource(ctx, "s3", "git", "https://example.com/z.git", "admin")
	require.NoError(t, err)
	require.NoError(t, svc.ApproveSource(ctx, src.ID, "admin"))

	_, err = svc.Install(ctx, service.PluginInstallInput{
		PluginID: "analytics", SourceID: src.ID, Manifest: validManifestJSON,
	})
	require.NoError(t, err)

	versions, err := svc.ListVersions(ctx, "analytics")
	require.NoError(t, err)
	require.Len(t, versions, 2)
	require.Equal(t, "upgrade", versions[0].Note, "最新一条是升级")
}

// 回滚到指定历史版本必须成功并再落一条 rollback 历史。
func TestRollbackToVersion(t *testing.T) {
	svc, _, _ := managedPlugin(t)
	ctx := context.Background()
	src, err := svc.CreateSource(ctx, "s4", "git", "https://example.com/w.git", "admin")
	require.NoError(t, err)
	require.NoError(t, svc.ApproveSource(ctx, src.ID, "admin"))
	_, err = svc.Install(ctx, service.PluginInstallInput{
		PluginID: "analytics", SourceID: src.ID, Manifest: validManifestJSON,
	})
	require.NoError(t, err)

	versions, err := svc.ListVersions(ctx, "analytics")
	require.NoError(t, err)
	require.Len(t, versions, 2)
	oldest := versions[len(versions)-1]

	require.NoError(t, svc.RollbackAs(ctx, "analytics", oldest.ID, "dave"))

	after, err := svc.ListVersions(ctx, "analytics")
	require.NoError(t, err)
	// 回滚本身是一次重装（upgrade 记录）+ 一条显式的 rollback 标记。
	require.Len(t, after, 4)
	require.Equal(t, "rollback", after[0].Note)
	require.Equal(t, "dave", after[0].ActorID)
}

// 预览必须返回能力清单、依赖清单与「是否已安装」，且不落库。
func TestPreviewReturnsCapsAndDeps(t *testing.T) {
	svc, store := newPluginTestSvc(t)
	ff := &fakeFetcher{}
	svc.SetFetcher(ff)
	ctx := context.Background()
	src, err := svc.CreateSource(ctx, "s", "git", "https://example.com/p.git", "admin")
	require.NoError(t, err)
	require.NoError(t, svc.ApproveSource(ctx, src.ID, "admin"))

	prev, err := svc.Preview(ctx, service.PluginInstallInput{
		PluginID: "previewme", SourceID: src.ID, Manifest: validManifestJSON,
	})
	require.NoError(t, err)
	require.Equal(t, "previewme", prev.PluginID)
	require.Equal(t, []string{"posts:write"}, prev.Capabilities)
	require.False(t, prev.AlreadyInstalled)
	require.Equal(t, "https://example.com/p.git", prev.SourceURL)

	var plugins []model.Plugin
	require.NoError(t, store.SQL().DB().Find(&plugins).Error)
	require.Empty(t, plugins, "预览不得落库")
}

// 未审批来源不可预览（与安装同一信任门）。
func TestPreviewRejectsUnapprovedSource(t *testing.T) {
	svc, _ := newPluginTestSvc(t)
	ctx := context.Background()
	src, err := svc.CreateSource(ctx, "s", "git", "https://example.com/p.git", "admin")
	require.NoError(t, err)

	_, err = svc.Preview(ctx, service.PluginInstallInput{
		PluginID: "previewme", SourceID: src.ID, Manifest: validManifestJSON,
	})
	require.Error(t, err)
}

// ── 2026-12-03 一致性修复的回归网 ──────────────────────────────

// 卸载必须清掉磁盘目录：Fetch 对非空目录一律拒绝，不清的话同一 ID 的插件
// 从此再也装不回来（症状是「卸载后重装报『目录非空』」）。
func TestUninstallRemovesPluginDir(t *testing.T) {
	svc, _, store := managedPlugin(t)
	ctx := context.Background()

	var inst model.PluginInstall
	require.NoError(t, store.SQL().DB().Where("plugin_id = ?", "analytics").First(&inst).Error)
	require.NoError(t, os.MkdirAll(inst.Dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(inst.Dir, "index.js"), []byte("// x"), 0o644))

	require.NoError(t, svc.Uninstall(ctx, "analytics"))

	_, err := os.Stat(inst.Dir)
	require.True(t, os.IsNotExist(err), "卸载必须删掉插件代码目录，否则同 ID 再也装不回来")
}

// 卸载必须清掉版本历史，否则历史里留着已卸载插件的 manifest，
// 回滚还能把它「复活」成一个没有安装记录的幽灵。
func TestUninstallClearsVersionHistory(t *testing.T) {
	svc, _, store := managedPlugin(t)
	ctx := context.Background()

	var before []model.PluginVersion
	require.NoError(t, store.SQL().DB().Where("plugin_id = ?", "analytics").Find(&before).Error)
	require.NotEmpty(t, before, "安装应当落一条版本历史")

	require.NoError(t, svc.Uninstall(ctx, "analytics"))

	var after []model.PluginVersion
	require.NoError(t, store.SQL().DB().Where("plugin_id = ?", "analytics").Find(&after).Error)
	require.Empty(t, after, "卸载必须清掉版本历史")
}

// 升级失败必须**保留**旧安装记录，而不是删掉。
//
// 旧实现的失败路径无条件 s.installs.Delete(...)，结果是「旧进程已停、安装记录
// 消失、plugins 行留着新 manifest」——三份状态互相矛盾且无法从后台自愈。
func TestUpgradeFailureKeepsPreviousInstall(t *testing.T) {
	svc, rt, store := managedPlugin(t)
	ctx := context.Background()

	var before model.PluginInstall
	require.NoError(t, store.SQL().DB().Where("plugin_id = ?", "analytics").First(&before).Error)

	// 让下一次 StartPlugin 失败（模拟升级时新版本起不来）。
	rt.failStart = errors.New("node not found")

	_, err := svc.Install(ctx, service.PluginInstallInput{
		PluginID: "analytics", SourceID: before.SourceID, Manifest: validManifestJSON,
	})
	require.Error(t, err)

	var after model.PluginInstall
	require.NoError(t, store.SQL().DB().Where("plugin_id = ?", "analytics").First(&after).Error,
		"升级失败必须保留旧安装记录，不能删掉")
	require.Equal(t, before.ID, after.ID)
}

// 退避窗口内停用必须真的停掉：此时进程已死（Running=false），但 supervisor
// 仍在，退避结束会自己拉起来。只看 Running 会漏掉这段窗口。
func TestSetEnabledStopsDuringBackoffWindow(t *testing.T) {
	svc, rt, _ := managedPlugin(t)
	ctx := context.Background()

	rt.crash("analytics")
	require.False(t, rt.Running("analytics"))
	require.True(t, rt.Managed("analytics"), "崩溃后退避窗口：进程死了但宿主仍托管")

	require.NoError(t, svc.SetEnabled(ctx, "analytics", false))
	require.Equal(t, []string{"analytics"}, rt.stopped, "退避窗口内停用也必须 StopPlugin")
	require.False(t, rt.Managed("analytics"), "StopPlugin 必须摘掉 supervisor，否则退避结束会复活")
}

// 退避窗口内卸载同理：不能留下「卸载成功、几秒后插件又回来了」。
func TestUninstallStopsDuringBackoffWindow(t *testing.T) {
	svc, rt, _ := managedPlugin(t)
	ctx := context.Background()

	rt.crash("analytics")
	require.NoError(t, svc.Uninstall(ctx, "analytics"))
	require.Equal(t, []string{"analytics"}, rt.stopped, "退避窗口内卸载也必须 StopPlugin")
}

// 退避窗口内启用不该再 Start：宿主仍在托管，StartPlugin 会撞上占位检查
// 返回一个管理员无法自愈的错误。
func TestSetEnabledSkipsStartWhenAlreadyManaged(t *testing.T) {
	svc, rt, _ := managedPlugin(t)
	ctx := context.Background()

	rt.crash("analytics")
	require.NoError(t, svc.SetEnabled(ctx, "analytics", true))
	require.Equal(t, []string{"analytics"}, rt.started,
		"已在托管中（退避等待重启）时不该重复 StartPlugin")
}

// 停用后即使安装记录还停在 running，重启恢复也不得拉起它。
// enabled 是管理员意图的唯一真相。
func TestListResumableSkipsDisabledPlugins(t *testing.T) {
	svc, _, store := managedPlugin(t)
	ctx := context.Background()

	items, err := svc.ListResumable(ctx)
	require.NoError(t, err)
	require.Len(t, items, 1, "启用的 running 插件应当可恢复")

	require.NoError(t, svc.SetEnabled(ctx, "analytics", false))
	// 把状态手工改回 running，模拟「停用后进程被强杀、状态没来得及落 stopped」。
	require.NoError(t, store.SQL().DB().Model(&model.PluginInstall{}).
		Where("plugin_id = ?", "analytics").Update("status", model.PluginStatusRunning).Error)

	items, err = svc.ListResumable(ctx)
	require.NoError(t, err)
	require.Empty(t, items, "enabled=false 的插件不得被恢复，哪怕状态列还写着 running")
}

// 来源地址在**登记时**就要校验形态：留到安装才报错会让管理员审批一条
// 看上去正常、实际永远装不上的地址。
func TestCreateSourceRejectsInvalidURL(t *testing.T) {
	svc, _ := newPluginTestSvc(t)
	ctx := context.Background()

	for _, u := range []string{"file:///etc/passwd", "--upload-pack=touch /tmp/x", "not a url"} {
		_, err := svc.CreateSource(ctx, "bad", "git", u, "admin")
		require.Error(t, err, "来源地址 %q 必须在登记时被拒", u)
	}
	_, err := svc.CreateSource(ctx, "ok", "git", "https://example.com/x.git", "admin")
	require.NoError(t, err)
}

// 已拒绝的来源不能一键改成已批准：那会抹掉「谁在什么时候否决过这个地址」。
func TestRejectedSourceCannotBeApprovedDirectly(t *testing.T) {
	svc, _ := newPluginTestSvc(t)
	ctx := context.Background()

	src, err := svc.CreateSource(ctx, "x", "git", "https://example.com/x.git", "admin")
	require.NoError(t, err)
	require.NoError(t, svc.RejectSource(ctx, src.ID, "admin2"))

	err = svc.ApproveSource(ctx, src.ID, "admin2")
	require.Error(t, err)
	require.Contains(t, err.Error(), "重新登记")
}

// 状态迁移表：合法迁移通过，非法迁移必须被识别。
func TestPluginStatusTransitionTable(t *testing.T) {
	require.True(t, model.CanTransitionPluginStatus(model.PluginStatusInstalled, model.PluginStatusRunning))
	require.True(t, model.CanTransitionPluginStatus(model.PluginStatusRunning, model.PluginStatusCrashed))
	require.True(t, model.CanTransitionPluginStatus(model.PluginStatusCrashed, model.PluginStatusRunning))
	require.True(t, model.CanTransitionPluginStatus(model.PluginStatusRunning, model.PluginStatusRunning),
		"自迁移必须合法：崩溃回调可能对同一次崩溃触发多次")
	require.False(t, model.CanTransitionPluginStatus(model.PluginStatusStopped, model.PluginStatusCrashed),
		"已停止的插件不会崩溃——这条迁移只可能是状态漂移")
	require.True(t, model.CanTransitionPluginStatus("", model.PluginStatusRunning), "首次写入合法")
}

// 装进来的插件必须能查到「批准过哪些能力」，装完就查不到等于批准完就失忆。
func TestInstallPersistsCapabilitySnapshot(t *testing.T) {
	_, _, store := managedPlugin(t)

	var row model.Plugin
	require.NoError(t, store.SQL().DB().Where("id = ?", "analytics").First(&row).Error)
	require.JSONEq(t, `["posts:write"]`, row.Capabilities)

	var inst model.PluginInstall
	require.NoError(t, store.SQL().DB().Where("plugin_id = ?", "analytics").First(&inst).Error)
	require.JSONEq(t, `["posts:write"]`, inst.Caps)
}

// 升级失败时 plugins 行也必须回滚到旧 manifest。
//
// 只恢复安装记录不够：plugins 行在失败前已被写成新 manifest，磁盘是旧代码，
// 于是「库里声明 X、实际跑 Y」——重启恢复会按新 manifest 拉起旧代码。
func TestUpgradeFailureRestoresPluginRow(t *testing.T) {
	svc, rt, store := managedPlugin(t)
	ctx := context.Background()

	var before model.Plugin
	require.NoError(t, store.SQL().DB().Where("id = ?", "analytics").First(&before).Error)

	// 一份与首装不同的 manifest（版本号不同），模拟真正的升级。
	const upgraded = `{"name":"hello","version":"2.0.0","protocol_version":"1",
		"hooks":["post.created"],"capabilities":["posts:write"]}`
	rt.failStart = errors.New("node not found")
	_, err := svc.Install(ctx, service.PluginInstallInput{
		PluginID: "analytics", SourceID: before.SourceID, Manifest: upgraded,
	})
	require.Error(t, err)

	var after model.Plugin
	require.NoError(t, store.SQL().DB().Where("id = ?", "analytics").First(&after).Error)
	require.Equal(t, before.Version, after.Version, "升级失败必须把版本回滚到旧值")
	require.Equal(t, before.Manifest, after.Manifest, "升级失败必须把 manifest 回滚到旧值")
}
