import { readFileSync } from 'node:fs';

/**
 * 插件契约的唯一来源是后端 `internal/plugin`（`plugin.PluginContract()`），
 * 由 `go run main.go plugin-contract` 导出成本文件旁边的 `contract.json`。
 *
 * 为什么不让 CLI 自己维护钩子/能力清单：此前它们是三份手抄副本（后端
 * `knownHooks`/`knownCapabilities`、init 模板、README），加一个钩子要记得
 * 改三处，漏一处不会报错——症状是插件装得上、静默收不到调用。现在清单
 * 从契约派生，后端仍是唯一事实来源，漂移在 `pnpm test` 里立刻可见。
 */
export interface ContractHook {
	name: string;
	/** 该钩子在 eventbus 上的事件名；缺省表示不经事件总线（cron.daily）。 */
	event?: string;
}

export interface ContractAPI {
	method: string;
	capability: string;
	write: boolean;
	schema: Record<string, unknown>;
}

export interface Contract {
	protocol_version: string;
	hooks: ContractHook[];
	capabilities: string[];
	apis: ContractAPI[];
}

const CONTRACT_URL = new URL('../contract.json', import.meta.url);

let cached: Contract | undefined;

/** 读取契约（进程内缓存：它是构建产物，运行期不会变）。 */
export function loadContract(): Contract {
	if (cached) return cached;
	cached = JSON.parse(readFileSync(CONTRACT_URL, 'utf8')) as Contract;
	return cached;
}

/** 契约里声明的钩子名，按契约顺序。 */
export function knownHooks(): string[] {
	return loadContract().hooks.map((h) => h.name);
}

/** 契约里声明的能力名，按契约顺序。 */
export function knownCapabilities(): string[] {
	return loadContract().capabilities;
}

/** 方法名 → 所需能力。用于 mock 宿主复现真实宿主的 capability 校验。 */
export function capabilityOfAPI(): Map<string, string> {
	return new Map(loadContract().apis.map((a) => [a.method, a.capability]));
}

export interface ManifestValidation {
	errors: string[];
	warnings: string[];
}

/**
 * 按契约校验 plugin.json。
 *
 * 两个方向刻意不对称，与后端 ParseManifest / Validate 保持一致：
 * - 未知钩子 → **警告**（后端丢弃而不报错，老插件不该因核心新增钩子而装不上）；
 * - 未知能力 → **错误**（能力决定权限，写错一个字符就该在本地暴露）。
 */
export function validateManifest(raw: unknown): ManifestValidation {
	const errors: string[] = [];
	const warnings: string[] = [];
	const contract = loadContract();

	if (typeof raw !== 'object' || raw === null) {
		return { errors: ['plugin.json 必须是 JSON 对象'], warnings };
	}
	const m = raw as Record<string, unknown>;

	if (typeof m.name !== 'string' || !m.name.trim()) errors.push('缺少 name');
	if (typeof m.version !== 'string' || !m.version.trim()) errors.push('缺少 version');
	if (m.protocol_version !== contract.protocol_version) {
		errors.push(`protocol_version 必须是 "${contract.protocol_version}"，实际是 ${JSON.stringify(m.protocol_version)}`);
	}

	const entry = typeof m.entry === 'string' && m.entry ? m.entry : 'index.js';
	if (entry.startsWith('/') || entry.split(/[/\\]/).includes('..')) {
		errors.push(`entry 必须是插件目录内的相对路径，实际是 ${entry}`);
	}

	const hooks = Array.isArray(m.hooks) ? m.hooks : [];
	if (hooks.length === 0) errors.push('hooks 不能为空（没有钩子的插件没有任何入口）');
	const known = new Set(knownHooks());
	for (const h of hooks) {
		if (typeof h !== 'string') {
			errors.push('hooks 的元素必须是字符串');
			continue;
		}
		if (!known.has(h)) warnings.push(`未知钩子 ${h} 会被站点丢弃（不会报错，但也不会触发）`);
	}

	const caps = Array.isArray(m.capabilities) ? m.capabilities : [];
	const knownCaps = new Set(knownCapabilities());
	for (const c of caps) {
		if (typeof c !== 'string') {
			errors.push('capabilities 的元素必须是字符串');
			continue;
		}
		if (!knownCaps.has(c)) errors.push(`未知 capability ${c}（可用：${[...knownCaps].join(' ')}）`);
	}

	return { errors, warnings };
}

/** 后端对插件 ID 的形态要求（service/plugin.go 的 pluginIDPattern）。 */
export const PLUGIN_ID_PATTERN = /^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/;
