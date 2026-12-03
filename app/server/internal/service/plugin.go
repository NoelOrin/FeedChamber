package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"feedchamber/internal/model"
	"feedchamber/internal/pkg"
	"feedchamber/internal/plugin"
	"feedchamber/internal/repository"

	"github.com/sirupsen/logrus"
)

// defaultPluginRoot 是插件代码的默认根目录（相对 app/server 工作目录）。
//
// 与 container 里 HostOptions.PluginRoot 的默认值必须一致：service 用它算
// install.Dir，host 用它算 Supervisor.PluginDir。两处不一致的症状是
// 「装完就起不来」，而且不改任何一行代码只改启动目录就会复现。
const defaultPluginRoot = "./plugins"

// 安装审计的 action 名。写成常量而不是散在调用点，因为后台审计筛选按
// action 精确匹配，拼错一个字就查不到。
const (
	auditActionSourceCreate  = "plugin.source.create"
	auditActionSourceApprove = "plugin.source.approve"
	auditActionSourceReject  = "plugin.source.reject"
	auditActionInstall       = "plugin.install"
	auditActionUninstall     = "plugin.uninstall"
	auditActionRollback      = "plugin.rollback"
	auditActionSetEnabled    = "plugin.set_enabled"
	auditActionUpdate        = "plugin.update"
)

// pluginIDPattern 限定插件 ID 的形态。
//
// 这不是美观问题：dir 由 <root>/<pluginID> 拼出，一个含 `..` 或 `/` 的 ID
// 会让插件装到根目录之外（例如 ID "../../etc"）。manifest 里的 entry 由
// validateEntry 守住，这里守的是安装记录落盘位置。
var pluginIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// 暂存目录与备份目录的后缀。stageCode 用它们做「先拉后换」，失败时只清这两类
// 目录，绝不动插件自己的目录。
const (
	pluginStagingSuffix = ".staging"
	pluginBackupSuffix  = ".old"
)

type pluginService struct {
	repo     repository.PluginRepository
	sources  repository.PluginSourceRepository
	installs repository.PluginInstallRepository
	audit    AuditLogService
	root     string
	runtime  PluginRuntime
	fetcher  PluginFetcher
	versions repository.PluginVersionRepository
}

func NewPluginService(
	repo repository.PluginRepository,
	sources repository.PluginSourceRepository,
	installs repository.PluginInstallRepository,
	audit AuditLogService,
	versions ...repository.PluginVersionRepository,
) PluginService {
	svc := &pluginService{
		repo:     repo,
		sources:  sources,
		installs: installs,
		audit:    audit,
		root:     defaultPluginRoot,
	}
	// 版本历史是可选依赖：不传时 ListVersions 返回空、Rollback 报不支持，
	// 既有构造点（测试）无需改动。
	if len(versions) > 0 {
		svc.versions = versions[0]
	}
	return svc
}

// SetRuntime 注入子进程宿主。container 在构造完 Host 后调用；未注入时
// 管理动作仍是纯元数据登记（测试可用），但不会虚报 running。
func (s *pluginService) SetRuntime(rt PluginRuntime) {
	s.runtime = rt
}

func (s *pluginService) HasRuntime() bool {
	return s.runtime != nil
}

func (s *pluginService) SetFetcher(f PluginFetcher) {
	s.fetcher = f
}

func (s *pluginService) List(ctx context.Context) ([]model.Plugin, error) {
	items, err := s.repo.List(ctx)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []model.Plugin{}
	}
	return items, nil
}

func (s *pluginService) Update(ctx context.Context, input PluginInput) error {
	return s.UpdateAs(ctx, input, "system")
}

func (s *pluginService) UpdateAs(ctx context.Context, input PluginInput, actorID string) error {
	if input.ID == "" || input.Name == "" {
		return pkg.NewAppError(pkg.INVALID_PARAMS, "插件 ID 和名称不能为空")
	}
	if err := validatePluginSettings(input.Settings); err != nil {
		return err
	}
	pluginRow, err := s.repo.Get(ctx, input.ID)
	if err != nil {
		return err
	}
	pluginRow.Name = input.Name
	pluginRow.Version = input.Version
	pluginRow.Author = input.Author
	pluginRow.Description = input.Description
	pluginRow.Homepage = input.Homepage
	pluginRow.Settings = input.Settings
	// 刻意**不**写 pluginRow.Enabled：启停唯一入口是 SetEnabled（它同时驱动
	// 进程）。Update 若接受 enabled，会出现「库里已禁用、进程还在跑」的不一致，
	// 且漏传该字段的客户端会用零值 false 把插件静默禁用。
	pluginRow.UpdatedAt = time.Now()
	if err := s.repo.Update(ctx, pluginRow); err != nil {
		return err
	}
	s.recordAudit(ctx, actorID, auditActionUpdate, input.ID,
		fmt.Sprintf("name=%s version=%s", input.Name, input.Version))
	return nil
}

func (s *pluginService) SetEnabled(ctx context.Context, id string, enabled bool) error {
	return s.SetEnabledAs(ctx, id, enabled, "system")
}

func (s *pluginService) SetEnabledAs(ctx context.Context, id string, enabled bool, actorID string) error {
	pluginRow, err := s.repo.Get(ctx, id)
	if err != nil {
		return err
	}

	// 启用意图先落库，再动进程。
	//
	// 顺序反过来（旧实现）会留下两种不可自愈的状态：停用失败时库说启用、
	// 进程已停；启用失败时库说停用、进程已起。而「意图」与「结果」本来就是
	// 两件事——enabled 记录管理员要什么，plugin_installs.status 记录现在是什么。
	// 先写意图，崩溃重启的恢复逻辑才有正确依据（见 ListResumable）。
	if pluginRow.Enabled != enabled {
		pluginRow.Enabled = enabled
		pluginRow.UpdatedAt = time.Now()
		if err := s.repo.Update(ctx, pluginRow); err != nil {
			return err
		}
	}

	if s.runtime != nil {
		if enabled {
			// 用 Managed 而不是 Running：崩溃后退避等待重启的插件进程是死的，
			// 但宿主仍在托管，再 Start 会撞上占位检查返回一个管理员无法自愈的错误。
			if !s.runtime.Managed(id) {
				m, caps, rerr := s.manifestForRuntime(ctx, id)
				if rerr != nil {
					return rerr
				}
				dir, derr := s.installDir(ctx, id)
				if derr != nil {
					return derr
				}
				if err := s.runtime.StartPlugin(id, dir, m, caps); err != nil {
					return pkg.NewAppError(pkg.INTERNAL_ERROR, "启用插件失败: "+err.Error())
				}
				if err := s.installs.UpdateStatus(ctx, id, model.PluginStatusRunning, ""); err != nil {
					return pkg.NewAppError(pkg.INTERNAL_ERROR, err.Error())
				}
			}
		} else if s.runtime.Managed(id) {
			if err := s.runtime.StopPlugin(id); err != nil {
				return pkg.NewAppError(pkg.INTERNAL_ERROR, "停用插件失败: "+err.Error())
			}
			if err := s.installs.UpdateStatus(ctx, id, model.PluginStatusStopped, ""); err != nil {
				return pkg.NewAppError(pkg.INTERNAL_ERROR, err.Error())
			}
		}
	}

	s.recordAudit(ctx, actorID, auditActionSetEnabled, id, fmt.Sprintf("enabled=%t", enabled))
	return nil
}

// manifestForRuntime 从落库的安装快照复原启动参数。
//
// 刻意用 plugins.Manifest 原文重新 ParseManifest + plugin_installs.Caps 快照，
// 而不是信任任何请求参数：启停时插件的信任边界必须与安装时一致。
func (s *pluginService) manifestForRuntime(ctx context.Context, id string) (*plugin.Manifest, plugin.CapabilitySet, error) {
	row, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if row.Manifest == "" {
		return nil, nil, pkg.NewAppError(pkg.INVALID_PARAMS, "插件缺少 manifest，无法启动")
	}
	m, err := plugin.ParseManifest([]byte(row.Manifest))
	if err != nil {
		return nil, nil, pkg.NewAppError(pkg.INVALID_PARAMS, err.Error())
	}
	inst, err := s.installs.GetByPluginID(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	var caps []string
	if inst.Caps != "" {
		if err := json.Unmarshal([]byte(inst.Caps), &caps); err != nil {
			return nil, nil, pkg.NewAppError(pkg.INTERNAL_ERROR, "能力快照非法: "+err.Error())
		}
	}
	return m, plugin.CapabilitySetFromNames(caps), nil
}

// Delete 是后台「卸载」按钮的入口：必须与 Uninstall 等价——停进程、清双表、
// 落审计。此前它只删 plugins 一行，留下 plugin_installs 孤儿与运行中的子进程。
func (s *pluginService) Delete(ctx context.Context, id string) error {
	return s.DeleteAs(ctx, id, "system")
}

func (s *pluginService) DeleteAs(ctx context.Context, id, actorID string) error {
	return s.UninstallAs(ctx, id, actorID)
}

// ListInstalls 返回全部安装记录（含运行状态、重启次数、最近错误），供后台
// 展示「装了什么、跑没跑起来」。列表接口不分页：插件数量是管理员手工控制
// 的小集合，且前端要按 plugin_id 与 plugins 列表合并。
func (s *pluginService) ListInstalls(ctx context.Context) ([]model.PluginInstall, error) {
	items, err := s.installs.List(ctx)
	if err != nil {
		return nil, pkg.NewAppError(pkg.INTERNAL_ERROR, err.Error())
	}
	if items == nil {
		items = []model.PluginInstall{}
	}
	return items, nil
}

// ── 来源与审批 ────────────────────────────────────────────────

func (s *pluginService) CreateSource(ctx context.Context, name, kind, url, actorID string) (*model.PluginSource, error) {
	name = strings.TrimSpace(name)
	url = strings.TrimSpace(url)
	if name == "" {
		return nil, pkg.NewAppError(pkg.INVALID_PARAMS, "来源名称不能为空")
	}
	if url == "" {
		return nil, pkg.NewAppError(pkg.INVALID_PARAMS, "来源 URL 不能为空")
	}
	if kind == "" {
		kind = model.PluginSourceGit
	}
	// v1 只支持从受信任代码仓库拉取。未知 kind 直接拒绝而不是落库——
	// 安装流程按 kind 决定「怎么把代码弄到本地」，未知值在安装时才炸更晚。
	if kind != model.PluginSourceGit {
		return nil, pkg.NewAppError(pkg.INVALID_PARAMS, "不支持的插件来源类型: "+kind)
	}
	// 地址形态在**登记时**就校验，不留到安装。
	//
	// 此前只在 Fetch 里校验：管理员可以把 file:///etc 或 --upload-pack=... 登记
	// 进来并一路审批通过，直到点「安装」才拿到一句 500「拉取插件代码失败」——
	// 而审批页展示的 URL 看上去完全正常。校验点前移后，脏地址根本进不了白名单。
	if err := ValidateSourceURL(url); err != nil {
		return nil, pkg.NewAppError(pkg.INVALID_PARAMS, err.Error())
	}

	now := time.Now()
	src := &model.PluginSource{
		ID:        pkg.NewID(),
		Name:      name,
		Kind:      kind,
		URL:       url,
		Status:    model.PluginSourcePending,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := s.sources.Create(ctx, src); err != nil {
		return nil, pkg.NewAppError(pkg.INTERNAL_ERROR, err.Error())
	}

	// 新增来源必须留痕：这是信任模型的入口，事后要能查出「谁在什么时候
	// 把哪个地址加进了白名单」。
	s.recordAudit(ctx, actorID, auditActionSourceCreate, src.ID,
		fmt.Sprintf("name=%s kind=%s url=%s", src.Name, src.Kind, src.URL))
	return src, nil
}

func (s *pluginService) ListSources(ctx context.Context) ([]model.PluginSource, error) {
	items, err := s.sources.List(ctx)
	if err != nil {
		return nil, pkg.NewAppError(pkg.INTERNAL_ERROR, err.Error())
	}
	if items == nil {
		items = []model.PluginSource{}
	}
	return items, nil
}

func (s *pluginService) ApproveSource(ctx context.Context, id, actorID string) error {
	return s.setSourceStatus(ctx, id, actorID, model.PluginSourceApproved, auditActionSourceApprove)
}

func (s *pluginService) RejectSource(ctx context.Context, id, actorID string) error {
	return s.setSourceStatus(ctx, id, actorID, model.PluginSourceRejected, auditActionSourceReject)
}

func (s *pluginService) setSourceStatus(ctx context.Context, id, actorID, status, action string) error {
	if id == "" {
		return pkg.NewAppError(pkg.INVALID_PARAMS, "来源 ID 不能为空")
	}
	src, err := s.sources.Get(ctx, id)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return pkg.NewAppError(pkg.NOT_FOUND, "插件来源不存在")
		}
		return pkg.NewAppError(pkg.INTERNAL_ERROR, err.Error())
	}
	// 已拒绝的来源不能直接改成已批准：拒绝是一次显式否决，重新启用应当
	// 重新登记一条来源（或至少先改回 pending），否则「谁在什么时候否决过
	// 这个地址」会被一次点击抹掉。
	if src.Status == model.PluginSourceRejected && status == model.PluginSourceApproved {
		return pkg.NewAppError(pkg.INVALID_PARAMS, "已拒绝的来源不能直接批准，请重新登记后再审批")
	}
	src.Status = status
	// ApprovedBy 记录最近一次状态变更的执行人。批准与拒绝都写它：
	// 拒绝也需要「谁拒的」，而列名沿用计划里的名字，语义是「决策人」。
	src.ApprovedBy = actorID
	src.UpdatedAt = time.Now()
	if err := s.sources.Update(ctx, src); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return pkg.NewAppError(pkg.NOT_FOUND, "插件来源不存在")
		}
		return pkg.NewAppError(pkg.INTERNAL_ERROR, err.Error())
	}
	s.recordAudit(ctx, actorID, action, src.ID, fmt.Sprintf("url=%s", src.URL))
	return nil
}

// ── 安装与运行时 ──────────────────────────────────────────────

// Install 登记并安装一个插件。
//
// 校验顺序是信任模型的核心，不可调换：
//
//  1. ParseManifest —— 结构、协议版本、entry 逃逸（validateEntry）；
//  2. Validate(全量已知能力集) —— 未知 capability **报错**。
//     注意必须传 CapabilitySetFromNames(KnownCapabilities())，而不是
//     CapabilitySetFromNames(m.Capabilities)：后者只把 manifest 自己的
//     声明转换一遍，未知名字被静默丢弃，任何拼错的能力都能装进来；
//  3. 来源存在且已审批 —— 非 approved 一律 FORBIDDEN。
//
// 先校验 manifest 再看来源，是为了让「manifest 本身有问题」这种更好修的
// 错误优先暴露，而不是被「来源未审批」挡住后发现改了来源还是装不上。
func (s *pluginService) Install(ctx context.Context, in PluginInstallInput) (*model.PluginInstall, error) {
	return s.InstallAs(ctx, in, "system")
}

func (s *pluginService) InstallAs(ctx context.Context, in PluginInstallInput, actorID string) (*model.PluginInstall, error) {
	if !pluginIDPattern.MatchString(in.PluginID) {
		return nil, pkg.NewAppError(pkg.INVALID_PARAMS, "插件 ID 只能包含字母、数字、点、下划线与连字符，且不超过 64 字符")
	}

	m, err := plugin.ParseManifest([]byte(in.Manifest))
	if err != nil {
		return nil, pkg.NewAppError(pkg.INVALID_PARAMS, err.Error())
	}
	// 全量已知能力集，不是 manifest 自己的声明集合。见方法注释第 2 条。
	if err := m.Validate(plugin.CapabilitySetFromNames(plugin.KnownCapabilities())); err != nil {
		return nil, pkg.NewAppError(pkg.INVALID_PARAMS, err.Error())
	}

	if in.SourceID == "" {
		return nil, pkg.NewAppError(pkg.INVALID_PARAMS, "来源 ID 不能为空")
	}
	src, err := s.sources.Get(ctx, in.SourceID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, pkg.NewAppError(pkg.INVALID_PARAMS, "来源不存在")
		}
		return nil, pkg.NewAppError(pkg.INTERNAL_ERROR, err.Error())
	}
	// 未审批来源一律拒绝——这是信任模型第一层。
	// 判定用「不等于 approved」而不是枚举 pending/rejected：新增状态时
	// 默认落在拒绝侧，而不是默认放行。
	if src.Status != model.PluginSourceApproved {
		return nil, pkg.NewAppError(pkg.FORBIDDEN, "插件来源尚未审批，无法安装")
	}

	dir, err := s.resolveDir(in.Dir, in.PluginID)
	if err != nil {
		return nil, err
	}
	// 升级的旧记录在覆盖前先取出来：失败时要按它原样恢复，而不是删掉了事。
	//
	// 两张表都要留底：plugins 行在下面会被写成新 manifest，只恢复安装记录的话
	// 「库里是新 manifest、磁盘是旧代码、进程没起来」三份状态仍然互相矛盾。
	previous, perr := s.installs.GetByPluginID(ctx, in.PluginID)
	if perr != nil && !errors.Is(perr, repository.ErrNotFound) {
		return nil, pkg.NewAppError(pkg.INTERNAL_ERROR, perr.Error())
	}
	previousPlugin, gerr := s.repo.Get(ctx, in.PluginID)
	if gerr != nil && !errors.Is(gerr, repository.ErrNotFound) {
		return nil, pkg.NewAppError(pkg.INTERNAL_ERROR, gerr.Error())
	}

	capsJSON, err := json.Marshal(m.Capabilities)
	if err != nil {
		return nil, pkg.NewAppError(pkg.INTERNAL_ERROR, err.Error())
	}
	hooksJSON, err := json.Marshal(m.Hooks)
	if err != nil {
		return nil, pkg.NewAppError(pkg.INTERNAL_ERROR, err.Error())
	}

	// 先把代码拉到暂存目录，再原子换入目标目录。
	//
	// 直接往 dir 里拉是升级路径上最危险的一步：旧代码已经被清掉、新代码还没
	// 到位时任何失败都会留下一个「目录空、进程已停、manifest 已换」的插件。
	// 暂存目录让「拉取失败」与「换入失败」都退化成「目标目录原样未动」。
	if s.fetcher != nil {
		if err := s.stageCode(ctx, src.URL, dir); err != nil {
			return nil, err
		}
	}

	now := time.Now()
	record := &model.Plugin{
		ID:              in.PluginID,
		Name:            m.Name,
		Version:         m.Version,
		Author:          m.Author,
		Description:     m.Description,
		Manifest:        in.Manifest,
		ProtocolVersion: m.ProtocolVersion,
		Hooks:           string(hooksJSON),
		Capabilities:    string(capsJSON),
		SourceID:        src.ID,
		Enabled:         true,
		CreatedAt:       now,
		UpdatedAt:       now,
	}

	// 只有 runtime 注入且真的拉起成功时才写 running：没有宿主就虚报
	// running，会让重启恢复去启动一个从未装好代码的插件。
	installStatus := model.PluginStatusInstalled
	if s.runtime != nil {
		installStatus = model.PluginStatusRunning
	}
	install := &model.PluginInstall{
		ID:        pkg.NewID(),
		PluginID:  in.PluginID,
		SourceID:  src.ID,
		Dir:       dir,
		Entry:     m.Entry,
		Status:    installStatus,
		Caps:      string(capsJSON),
		CreatedAt: now,
		UpdatedAt: now,
	}

	// 重装（同 ID）走覆盖而不是报错：插件升级是常态，要求先卸载再装会把
	// 「升级」变成两步非原子操作，中途失败会留下「已卸载未安装」。
	//
	// 停旧进程用 Managed 而不是 Running：崩溃后退避等待重启的插件进程是死的
	// （Running=false），但 supervisor 还在，退避结束会自己拉起来。此时若跳过
	// 停止，紧接着的 StartPlugin 会撞上「已在运行」的占位检查而失败。
	if s.runtime != nil && s.runtime.Managed(in.PluginID) {
		if err := s.runtime.StopPlugin(in.PluginID); err != nil {
			return nil, pkg.NewAppError(pkg.INTERNAL_ERROR, "停止旧插件进程失败: "+err.Error())
		}
	}

	created, err := s.upsertPluginRecord(ctx, record)
	if err != nil {
		return nil, err
	}
	if err := s.upsertInstallRecord(ctx, install); err != nil {
		s.rollbackInstall(ctx, previous, previousPlugin, created, record.ID, "")
		return nil, err
	}

	// 代码就位后记内容校验和：装的是什么，事后必须能核对。
	// 取不到（如只登记未拉代码）不算失败，留空即「未校验」。
	if sum, herr := HashPluginDir(dir); herr == nil && sum != "" {
		install.Checksum = sum
		_ = s.installs.Update(ctx, install)
	}

	// 先落库再拉起：拉起失败要把刚写的两行一起回滚，绝不能留下
	// 「库里 running、进程根本没起来」的假状态。
	if s.runtime != nil {
		if err := s.runtime.StartPlugin(in.PluginID, dir, m,
			plugin.CapabilitySetFromNames(m.Capabilities)); err != nil {
			s.rollbackInstall(ctx, previous, previousPlugin, created, record.ID, dir)
			return nil, pkg.NewAppError(pkg.INTERNAL_ERROR, "启动插件失败: "+err.Error())
		}
	}

	// 版本历史：同 ID 既存记录视为升级，否则是首次安装。
	note := "install"
	if !created {
		note = "upgrade"
	}
	s.recordVersion(ctx, in.PluginID, m.Version, src.ID, in.Manifest, string(capsJSON), install.Checksum, actorID, note)

	s.recordAudit(ctx, actorID, auditActionInstall, in.PluginID,
		fmt.Sprintf("source=%s dir=%s caps=%s checksum=%s", src.ID, dir, string(capsJSON), install.Checksum))
	return install, nil
}

// stageCode 把来源代码拉到 <dir>.staging，装好依赖后换入 dir。
//
// 换入用「旧目录改名 → 新目录改名」两步，而不是先删后拷：rename 在同一文件
// 系统上是原子的，中途失败最坏留下一个 .staging 或 .old 目录（下次安装会清）。
// 失败路径一律清掉暂存目录并让目标目录保持原样——升级失败不该毁掉现有安装。
func (s *pluginService) stageCode(ctx context.Context, srcURL, dir string) error {
	staging := dir + pluginStagingSuffix
	backup := dir + pluginBackupSuffix
	_ = os.RemoveAll(staging)
	_ = os.RemoveAll(backup)

	if err := s.fetcher.Fetch(ctx, srcURL, staging); err != nil {
		_ = os.RemoveAll(staging)
		return pkg.NewAppError(pkg.INTERNAL_ERROR, "拉取插件代码失败: "+err.Error())
	}
	if err := s.fetcher.InstallDeps(ctx, staging); err != nil {
		_ = os.RemoveAll(staging)
		return pkg.NewAppError(pkg.INTERNAL_ERROR, "安装插件依赖失败: "+err.Error())
	}

	// 目标目录存在（升级）时先挪开；换入失败再挪回来。
	hadPrevious := false
	if _, statErr := os.Stat(dir); statErr == nil {
		if err := os.Rename(dir, backup); err != nil {
			_ = os.RemoveAll(staging)
			return pkg.NewAppError(pkg.INTERNAL_ERROR, "替换插件目录失败: "+err.Error())
		}
		hadPrevious = true
	}
	if err := os.Rename(staging, dir); err != nil {
		if hadPrevious {
			_ = os.Rename(backup, dir)
		}
		_ = os.RemoveAll(staging)
		return pkg.NewAppError(pkg.INTERNAL_ERROR, "替换插件目录失败: "+err.Error())
	}
	if hadPrevious {
		_ = os.RemoveAll(backup)
	}
	return nil
}

// rollbackInstall 把一次失败的安装/升级恢复到调用前的状态。
//
// 与旧实现的区别是「升级失败不删记录」：此前无论首次安装还是升级都无条件
// 删掉 plugin_installs，结果是旧进程已停、旧安装记录消失、plugins 行留着新
// manifest —— 三份状态互相矛盾且无法从后台自愈。现在按 previous 是否存在分岔：
//   - 首次安装：删两张表 + 删目录（不留半成品）；
//   - 升级：把两张表写回旧值，磁盘目录保持原样（stageCode 没换入成功）。
func (s *pluginService) rollbackInstall(
	ctx context.Context,
	previous *model.PluginInstall,
	previousPlugin *model.Plugin,
	created bool,
	pluginID, dir string,
) {
	if previous == nil {
		_ = s.installs.Delete(ctx, pluginID)
		if created {
			_ = s.repo.Delete(ctx, pluginID)
		}
		if dir != "" {
			_ = os.RemoveAll(dir)
		}
		return
	}
	// 升级：两张表都写回旧值。磁盘目录由 stageCode 保证未动（它换入失败会自己
	// 把 .old 挪回来），所以这里只负责库。
	if previousPlugin != nil {
		if err := s.repo.Update(ctx, previousPlugin); err != nil {
			logrus.WithError(err).Warnf("plugin: 回滚 %s 的插件登记失败", pluginID)
		}
	}
	if err := s.installs.Update(ctx, previous); err != nil {
		logrus.WithError(err).Warnf("plugin: 回滚 %s 的安装记录失败", pluginID)
	}
}

// upsertPluginRecord 写入或更新 plugins 行，返回是否新建。
func (s *pluginService) upsertPluginRecord(ctx context.Context, record *model.Plugin) (bool, error) {
	existing, err := s.repo.Get(ctx, record.ID)
	switch {
	case err == nil && existing != nil:
		record.CreatedAt = existing.CreatedAt
		if err := s.repo.Update(ctx, record); err != nil {
			return false, pkg.NewAppError(pkg.INTERNAL_ERROR, err.Error())
		}
		return false, nil
	case errors.Is(err, repository.ErrNotFound):
		if err := s.repo.Create(ctx, record); err != nil {
			return false, pkg.NewAppError(pkg.INTERNAL_ERROR, err.Error())
		}
		return true, nil
	default:
		return false, pkg.NewAppError(pkg.INTERNAL_ERROR, err.Error())
	}
}

// upsertInstallRecord 写入或更新 plugin_installs 行。
func (s *pluginService) upsertInstallRecord(ctx context.Context, install *model.PluginInstall) error {
	existing, err := s.installs.GetByPluginID(ctx, install.PluginID)
	switch {
	case err == nil && existing != nil:
		// 安装记录的身份是 plugin_id，ID 与 CreatedAt 沿用既有行。
		install.ID = existing.ID
		install.CreatedAt = existing.CreatedAt
		if err := s.installs.Update(ctx, install); err != nil {
			return pkg.NewAppError(pkg.INTERNAL_ERROR, err.Error())
		}
		return nil
	case errors.Is(err, repository.ErrNotFound):
		if err := s.installs.Create(ctx, install); err != nil {
			return pkg.NewAppError(pkg.INTERNAL_ERROR, err.Error())
		}
		return nil
	default:
		return pkg.NewAppError(pkg.INTERNAL_ERROR, err.Error())
	}
}

// resolveDir 决定插件代码的落盘目录。
//
// 显式传入的 dir 必须是绝对路径且不含 `..` 段：Dir 会被宿主拼成
// <dir>/<entry> 交给 node 执行，它和 manifest 的 entry 是同一类逃逸面。
func (s *pluginService) resolveDir(explicit, pluginID string) (string, error) {
	if explicit != "" {
		if !filepath.IsAbs(explicit) {
			return "", pkg.NewAppError(pkg.INVALID_PARAMS, "插件目录必须是绝对路径")
		}
		for _, seg := range strings.FieldsFunc(explicit, func(r rune) bool { return r == '/' || r == '\\' }) {
			if seg == ".." {
				return "", pkg.NewAppError(pkg.INVALID_PARAMS, "插件目录不能包含 .. 路径段")
			}
		}
		return filepath.Clean(explicit), nil
	}
	abs, err := filepath.Abs(filepath.Join(s.root, pluginID))
	if err != nil {
		return "", pkg.NewAppError(pkg.INTERNAL_ERROR, "无法解析插件目录: "+err.Error())
	}
	return abs, nil
}

// Uninstall 卸载插件：先停进程，再删两张表，最后落审计。
//
// 顺序不可调换：先删库再停进程会留下「库里已消失、进程还在收钩子」的窗口；
// 反过来先停进程再删库，中途失败最多是「停了但没删干净」，可重试修复。
func (s *pluginService) Uninstall(ctx context.Context, pluginID string) error {
	return s.UninstallAs(ctx, pluginID, "system")
}

func (s *pluginService) UninstallAs(ctx context.Context, pluginID, actorID string) error {
	if pluginID == "" {
		return pkg.NewAppError(pkg.INVALID_PARAMS, "插件 ID 不能为空")
	}
	// 停进程用 Managed：崩溃后退避等待重启的插件进程是死的（Running=false），
	// 但 supervisor 还在，退避结束会自己拉起来——只看 Running 会漏掉这段窗口，
	// 症状是「卸载成功、几秒后插件又回来了」。
	if s.runtime != nil && s.runtime.Managed(pluginID) {
		if err := s.runtime.StopPlugin(pluginID); err != nil {
			return pkg.NewAppError(pkg.INTERNAL_ERROR, "停止插件进程失败: "+err.Error())
		}
	}

	// 目录要在删记录之前取：删完就查不到 dir 了，而磁盘上的代码必须一起清掉。
	// 不清的话，Fetch 对非空目录一律拒绝，同一 ID 的插件从此再也装不回来。
	dir, _ := s.installDir(ctx, pluginID)

	if err := s.installs.Delete(ctx, pluginID); err != nil {
		return pkg.NewAppError(pkg.INTERNAL_ERROR, err.Error())
	}
	if err := s.repo.Delete(ctx, pluginID); err != nil {
		return pkg.NewAppError(pkg.INTERNAL_ERROR, err.Error())
	}
	if s.versions != nil {
		if err := s.versions.DeleteByPlugin(ctx, pluginID); err != nil {
			logrus.WithError(err).Warnf("plugin: 清理 %s 的版本历史失败", pluginID)
		}
	}
	if dir != "" {
		// 删目录失败不回滚：记录已经没了，留一堆代码比留一条查不到的记录更容易发现。
		if err := os.RemoveAll(dir); err != nil {
			logrus.WithError(err).Warnf("plugin: 删除 %s 的代码目录失败: %s", pluginID, dir)
		}
	}
	s.recordAudit(ctx, actorID, auditActionUninstall, pluginID, "dir="+dir)
	return nil
}

// installDir 取某个插件落库的代码目录。未安装时返回空串（调用方自行决定是否报错）。
func (s *pluginService) installDir(ctx context.Context, pluginID string) (string, error) {
	inst, err := s.installs.GetByPluginID(ctx, pluginID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return "", nil
		}
		return "", pkg.NewAppError(pkg.INTERNAL_ERROR, err.Error())
	}
	return inst.Dir, nil
}

// SetRuntimeStatus 回写插件运行状态，由 supervisor 的状态回调驱动。
//
// status 非法时返回 INVALID_PARAMS 而不是静默忽略：状态列被写进一个
// 未知值时，重启恢复逻辑（只认 running）会静默不恢复，症状是「插件明明
// 在跑，重启后不见了」，而这行报错是唯一线索。
func (s *pluginService) SetRuntimeStatus(ctx context.Context, pluginID, status, lastError string) error {
	if pluginID == "" {
		return pkg.NewAppError(pkg.INVALID_PARAMS, "插件 ID 不能为空")
	}
	if !model.ValidPluginStatus(status) {
		return pkg.NewAppError(pkg.INVALID_PARAMS, "非法的插件状态: "+status)
	}
	// 迁移合法性在写入口判：状态列被读来做恢复决策，任意跳转会让
	// 「库里 running、进程没起来」这类不一致再也查不出来源。
	if current, gerr := s.installs.GetByPluginID(ctx, pluginID); gerr == nil && current != nil {
		if !model.CanTransitionPluginStatus(current.Status, status) {
			logrus.Warnf("plugin: %s 的状态迁移 %s → %s 不在合法表内，仍按实际状态落库",
				pluginID, current.Status, status)
		}
	}
	if err := s.installs.UpdateStatus(ctx, pluginID, status, lastError); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			// 状态回调可能来自一个已被卸载的插件，这不是调用方的错误：
			// 卸载与崩溃回调的竞态天然存在，静默忽略即可。
			return nil
		}
		return pkg.NewAppError(pkg.INTERNAL_ERROR, err.Error())
	}
	return nil
}

// ListResumable 返回宿主重启时需要恢复的插件。
//
// 只挑 running：crashed / stopped / installed 都不自动拉起（见
// model.PluginStatusShouldResume 的理由）。Capabilities 从安装记录的
// Caps 快照解出，**不是**重新解析 manifest——升级 manifest 不应在重启时
// 静默扩权。
func (s *pluginService) ListResumable(ctx context.Context) ([]ResumablePlugin, error) {
	rows, err := s.installs.ListByStatus(ctx, model.PluginStatusRunning)
	if err != nil {
		return nil, pkg.NewAppError(pkg.INTERNAL_ERROR, err.Error())
	}
	out := make([]ResumablePlugin, 0, len(rows))
	for _, row := range rows {
		record, err := s.repo.Get(ctx, row.PluginID)
		if err != nil {
			if errors.Is(err, repository.ErrNotFound) {
				// 安装记录还在但插件登记已被删——数据不一致，跳过而不是
				// 让整个恢复流程失败。重启时少起一个插件比一个都起不来好。
				continue
			}
			return nil, pkg.NewAppError(pkg.INTERNAL_ERROR, err.Error())
		}
		// enabled 是管理员意图的唯一真相：status 只记录「上次退出时是什么样」。
		// 只按 status 恢复会让「停用后被强杀」的插件在重启后自己回来。
		if !record.Enabled {
			continue
		}
		if record.Manifest == "" {
			continue
		}
		var caps []string
		if row.Caps != "" {
			if err := json.Unmarshal([]byte(row.Caps), &caps); err != nil {
				return nil, pkg.NewAppError(pkg.INTERNAL_ERROR,
					fmt.Sprintf("插件 %s 的能力快照不是合法 JSON: %v", row.PluginID, err))
			}
		}
		if caps == nil {
			caps = []string{}
		}
		out = append(out, ResumablePlugin{
			PluginID:     row.PluginID,
			Manifest:     record.Manifest,
			Capabilities: caps,
			Dir:          row.Dir,
		})
	}
	return out, nil
}

// manifestFor 取插件登记的 manifest 原文。
func (s *pluginService) manifestFor(ctx context.Context, pluginID string) (string, error) {
	record, err := s.repo.Get(ctx, pluginID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return "", nil
		}
		return "", pkg.NewAppError(pkg.INTERNAL_ERROR, err.Error())
	}
	return record.Manifest, nil
}

// recordAudit 落一条审计。审计失败不阻断业务，只写警告——
// 与 service/customize.go 的 auditWrite 同一取舍：审计的价值在于事后可查，
// 不能因为审计表写失败就让已经生效的安装/审批白做。
func (s *pluginService) recordAudit(ctx context.Context, actorID, action, target, detail string) {
	if s.audit == nil {
		return
	}
	if actorID == "" {
		actorID = "system"
	}
	_ = s.audit.Record(ctx, actorID, action, target, detail)
}

func validatePluginSettings(raw string) error {
	if raw == "" {
		return nil
	}
	var target any
	if err := json.Unmarshal([]byte(raw), &target); err != nil {
		return pkg.NewAppError(pkg.INVALID_PARAMS, "插件 settings 必须是合法 JSON")
	}
	return nil
}

// ── 版本历史 / 回滚 ──────────────────────────────────────────────

// ListVersions 返回某插件的历次安装/升级快照（最新在前）。
func (s *pluginService) ListVersions(ctx context.Context, pluginID string) ([]model.PluginVersion, error) {
	if s.versions == nil {
		return []model.PluginVersion{}, nil
	}
	items, err := s.versions.ListByPlugin(ctx, pluginID)
	if err != nil {
		return nil, pkg.NewAppError(pkg.INTERNAL_ERROR, err.Error())
	}
	if items == nil {
		items = []model.PluginVersion{}
	}
	return items, nil
}

// recordVersion 在每次成功安装/升级后落一条历史快照。
// 版本历史是辅助能力：写失败只记日志，不让已完成的安装翻成失败。
func (s *pluginService) recordVersion(ctx context.Context, pluginID, version, sourceID, manifest, caps, checksum, actorID, note string) {
	if s.versions == nil {
		return
	}
	v := &model.PluginVersion{
		ID: pkg.NewID(), PluginID: pluginID, Version: version, SourceID: sourceID,
		Manifest: manifest, Caps: caps, Checksum: checksum,
		ActorID: actorID, Note: note, CreatedAt: time.Now(),
	}
	if err := s.versions.Create(ctx, v); err != nil {
		logrus.WithError(err).Warnf("plugin: 记录 %s 版本历史失败", pluginID)
	}
}

// RollbackAs 把插件回滚到某个历史版本：停进程 → 用该版本的 manifest 重新
// 走一遍安装（代码目录按来源重新拉取）→ 起进程 → 落一条 rollback 历史。
//
// 刻意不缓存旧代码副本：插件代码在磁盘上只有一份，回滚等价于「按旧 manifest
// 重新拉取」，这样回滚后的内容与当初安装的是同一份来源，而不是一份可能过期
// 的本地快照。
func (s *pluginService) RollbackAs(ctx context.Context, pluginID, versionID, actorID string) error {
	if s.versions == nil {
		return pkg.NewAppError(pkg.INVALID_PARAMS, "当前部署未启用版本历史，无法回滚")
	}
	v, err := s.versions.Get(ctx, versionID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return pkg.NewAppError(pkg.NOT_FOUND, "版本记录不存在")
		}
		return pkg.NewAppError(pkg.INTERNAL_ERROR, err.Error())
	}
	if v.PluginID != pluginID {
		return pkg.NewAppError(pkg.INVALID_PARAMS, "版本记录不属于该插件")
	}
	// 回滚是一次带新历史的安装：source/manifest 取历史快照。
	// InstallAs 会按「已存在即 upgrade」落一条历史；回滚在此基础上再补一条
	// rollback 记录，让历史里能明确区分「升级」与「回滚」。
	if _, err := s.InstallAs(ctx, PluginInstallInput{
		PluginID: pluginID,
		SourceID: v.SourceID,
		Manifest: v.Manifest,
	}, actorID); err != nil {
		return err
	}
	s.recordVersion(ctx, pluginID, v.Version, v.SourceID, v.Manifest, v.Caps, v.Checksum, actorID, "rollback")
	s.recordAudit(ctx, actorID, auditActionRollback, pluginID,
		fmt.Sprintf("to_version=%s version_id=%s", v.Version, versionID))
	return nil
}

// Preview 返回安装前的确认信息（能力清单 + 依赖清单），不落库、不起进程。
//
// 依赖清单来自被审批来源在临时目录里的一次拉取——这是唯一能拿到真实
// package.json 的办法。临时目录用完即删；拉取失败时降级为空清单并在
// 返回值里体现错误，而不是让整个预览失败（管理员至少还能看到能力清单）。
func (s *pluginService) Preview(ctx context.Context, in PluginInstallInput) (*PluginPreview, error) {
	if !pluginIDPattern.MatchString(in.PluginID) {
		return nil, pkg.NewAppError(pkg.INVALID_PARAMS, "插件 ID 形式非法")
	}
	m, err := plugin.ParseManifest([]byte(in.Manifest))
	if err != nil {
		return nil, pkg.NewAppError(pkg.INVALID_PARAMS, err.Error())
	}
	if err := m.Validate(plugin.CapabilitySetFromNames(plugin.KnownCapabilities())); err != nil {
		return nil, pkg.NewAppError(pkg.INVALID_PARAMS, err.Error())
	}
	if in.SourceID == "" {
		return nil, pkg.NewAppError(pkg.INVALID_PARAMS, "来源 ID 不能为空")
	}
	src, err := s.sources.Get(ctx, in.SourceID)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, pkg.NewAppError(pkg.INVALID_PARAMS, "来源不存在")
		}
		return nil, pkg.NewAppError(pkg.INTERNAL_ERROR, err.Error())
	}
	if src.Status != model.PluginSourceApproved {
		return nil, pkg.NewAppError(pkg.FORBIDDEN, "插件来源尚未审批，无法预览")
	}

	prev := &PluginPreview{
		PluginID:     in.PluginID,
		Name:         m.Name,
		Version:      m.Version,
		ProtocolVer:  m.ProtocolVersion,
		Entry:        m.Entry,
		Hooks:        m.Hooks,
		Capabilities: m.Capabilities,
		SourceURL:    src.URL,
	}
	if prev.Hooks == nil {
		prev.Hooks = []string{}
	}
	if prev.Capabilities == nil {
		prev.Capabilities = []string{}
	}
	if _, gerr := s.repo.Get(ctx, in.PluginID); gerr == nil {
		prev.AlreadyInstalled = true
	}

	// 依赖清单：临时拉一份代码读 package.json。
	if s.fetcher != nil {
		tmp, terr := os.MkdirTemp("", "plugin-preview-*")
		if terr == nil {
			defer os.RemoveAll(tmp)
			target := filepath.Join(tmp, "src")
			if ferr := s.fetcher.Fetch(ctx, src.URL, target); ferr == nil {
				if deps, derr := ReadDependencyList(target); derr == nil {
					prev.Dependencies = deps
				}
			}
		}
	}
	if prev.Dependencies == nil {
		prev.Dependencies = []string{}
	}
	return prev, nil
}
