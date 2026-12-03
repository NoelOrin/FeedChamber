package plugin

import (
	"encoding/json"
	"sort"
)

// Contract 是插件体系的机器可读契约：钩子、能力、宿主 API 与它们的参数。
//
// 它存在的唯一理由是**消除手抄**。此前钩子清单与能力清单各有三份副本
// （本包的 knownHooks/knownCapabilities、`fbp init` 的模板、作者文档），
// 加一个钩子要记得改三处，漏一处不会报错——症状是插件静默收不到调用。
// 现在作者侧工具从这份契约派生，Go 侧仍是唯一事实来源。
type Contract struct {
	ProtocolVersion string         `json:"protocol_version"`
	Hooks           []ContractHook `json:"hooks"`
	Capabilities    []string       `json:"capabilities"`
	APIs            []ContractAPI  `json:"apis"`
}

// ContractHook 是一条语义钩子及其传输绑定。
type ContractHook struct {
	Name string `json:"name"`
	// Event 是它在 eventbus 上的事件名；空表示不经事件总线（cron.daily 由 ticker 驱动）。
	Event string `json:"event,omitempty"`
}

// ContractAPI 是一条宿主 API 的调用契约。
type ContractAPI struct {
	Method string `json:"method"`
	Cap    string `json:"capability"`
	Write  bool   `json:"write"`
	// Schema 是该方法的参数 JSON Schema（与运行期校验同源，见 schema.go）。
	Schema json.RawMessage `json:"schema"`
}

// Contract 导出当前契约。顺序确定（钩子按名排序、API 按注册顺序），
// 因为产物要进版本库并与代码做逐字节比对。
func PluginContract() Contract {
	hooks := KnownHooks()
	sort.Strings(hooks)
	out := Contract{
		ProtocolVersion: ProtocolVersion1,
		Hooks:           make([]ContractHook, 0, len(hooks)),
		Capabilities:    KnownCapabilities(),
		APIs:            make([]ContractAPI, 0, len(apiSpecs)),
	}
	events := HookEvents()
	for _, h := range hooks {
		out.Hooks = append(out.Hooks, ContractHook{Name: h, Event: events[h]})
	}
	schemas := APISchemas()
	for _, s := range apiSpecs {
		out.APIs = append(out.APIs, ContractAPI{
			Method: s.method,
			Cap:    s.cap,
			Write:  s.write,
			Schema: schemas[s.method],
		})
	}
	return out
}
