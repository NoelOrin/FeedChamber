package model

import "time"

// 插件运行状态。
//
//	installed ──StartPlugin──▶ running ──Stop──▶ stopped
//	                              │                 ▲
//	                              └──崩溃──▶ crashed┘
//
// 这张表只回答「**现在**是什么样」，不回答「应该是什么样」——后者是
// plugins.enabled（管理员意图）。两者必须分开：把意图塞进状态列会让
// 「停用后被强杀」和「崩溃等待重启」这类情形无法表达。宿主重启的恢复
// 判据因此是「enabled 且 status=running」（见 service.ListResumable），
// 不是单看状态。
//
// 没有 starting 这一档：进程拉起是同步的，中间态既没有观察窗口也没有
// 消费者，写进去只会让「停在 starting」成为一类查不出原因的脏数据。
const (
	PluginStatusInstalled = "installed"
	PluginStatusRunning   = "running"
	PluginStatusCrashed   = "crashed"
	PluginStatusStopped   = "stopped"
)

var pluginStatuses = []string{
	PluginStatusInstalled, PluginStatusRunning, PluginStatusCrashed, PluginStatusStopped,
}

// ValidPluginStatus 报告 s 是否是状态机里的合法状态。
func ValidPluginStatus(s string) bool {
	for _, v := range pluginStatuses {
		if v == s {
			return true
		}
	}
	return false
}

// PluginStatusShouldResume 决定宿主重启后是否拉起该插件。
//
// 调用方必须同时检查 plugins.enabled —— 本函数只回答「上次退出时它是否
// 在跑」，不回答「管理员是否希望它跑」。单看它会复活已被停用的插件。
func PluginStatusShouldResume(s string) bool {
	return s == PluginStatusRunning
}

// PluginStatusTransitions 是合法的状态迁移表。
//
// 允许自迁移（crashed → crashed）是刻意的：崩溃回调可能对同一次崩溃触发
// 多次（supervisor 的重启循环每代一次），把重复回调判成非法会让状态列
// 在竞态下写不进去。除此之外每一次迁移都必须是表里的一行——状态列的
// 价值在于「读它能相信」，而任意跳转（stopped → running）会让恢复逻辑
// 与真实进程彻底脱钩。
var PluginStatusTransitions = map[string][]string{
	PluginStatusInstalled: {PluginStatusRunning, PluginStatusCrashed, PluginStatusStopped},
	PluginStatusRunning:   {PluginStatusStopped, PluginStatusCrashed, PluginStatusRunning},
	PluginStatusCrashed:   {PluginStatusRunning, PluginStatusStopped, PluginStatusCrashed},
	PluginStatusStopped:   {PluginStatusRunning, PluginStatusStopped},
}

// CanTransitionPluginStatus 报告 from → to 是否合法。from 为空视为首次写入。
func CanTransitionPluginStatus(from, to string) bool {
	if from == "" || from == to {
		return ValidPluginStatus(to)
	}
	for _, v := range PluginStatusTransitions[from] {
		if v == to {
			return true
		}
	}
	return false
}

// PluginInstall 是一次插件安装的运行时记录。
//
// 与 model.Plugin 的分工：Plugin 是「登记了什么」（清单、能力、来源），
// PluginInstall 是「这一份装在哪个目录、当前什么状态」。
// 分开是因为将来可能同一条 Plugin 多实例（多站点托管），而 v1 只是一对一。
type PluginInstall struct {
	ID       string `gorm:"primaryKey;size:36" json:"id"`
	PluginID string `gorm:"size:64;not null;uniqueIndex" json:"plugin_id"`
	SourceID string `gorm:"size:36;index" json:"source_id"`
	// Dir 是插件代码在磁盘上的绝对路径。
	Dir    string `gorm:"size:512;not null" json:"dir"`
	Entry  string `gorm:"size:128;not null;default:'index.js'" json:"entry"`
	Status string `gorm:"size:16;not null;default:'installed';index" json:"status"`
	// Caps 是已授予的 capability（JSON 数组）。以授予时为准，
	// 之后 manifest 变化不自动扩权——改权需重新审批。
	Caps          string     `gorm:"type:text" json:"caps"`
	Restarts      int        `gorm:"not null;default:0" json:"restarts"`
	LastError     string     `gorm:"type:text" json:"last_error"`
	LastStartedAt *time.Time `json:"last_started_at,omitempty"`
	// Checksum 是插件目录内容的 sha256（排除 node_modules/.git）。用于
	// 「装的是不是同一份代码」的事后可查与升级前后的比对。
	Checksum  string    `gorm:"size:64" json:"checksum,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (PluginInstall) TableName() string { return "plugin_installs" }
