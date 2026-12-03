import { mkdir, writeFile } from 'node:fs/promises';
import { join } from 'node:path';
import { knownCapabilities, knownHooks, loadContract, PLUGIN_ID_PATTERN } from '../contract';

export interface InitOptions {
	/** 插件名，同时用作 plugin.json 的 name 与目录名。 */
	name: string;
	/** 生成到哪个目录（通常是 cwd）。 */
	dir: string;
	/** 入口语言。v1 只支持 js（模板内联协议客户端，零依赖）。 */
	lang?: 'js';
}

/**
 * 生成一个最小可用插件工程。
 *
 * 产物**零第三方依赖**：协议客户端内联在 index.js 里，不 import 任何
 * `@feedchamber/*` 包。这是刻意的——插件打包产物不该把 CLI 的版本
 * 绑进插件生命周期，否则 CLI 停更会让存量插件失效。
 *
 * 钩子与能力清单来自 `contract.json`（后端导出），不是写死的字面量。
 */
export async function initPlugin({ name, dir }: InitOptions): Promise<string> {
	// 插件 ID 决定磁盘目录（<root>/<pluginID>）与 KV 命名空间，形态必须与
	// 后端 service/plugin.go 的 pluginIDPattern 一致——否则工程能生成、
	// 却永远装不上，而错误要等到站长点「安装」才出现。
	if (!PLUGIN_ID_PATTERN.test(name)) {
		throw new Error(
			`插件名 ${JSON.stringify(name)} 非法：只能用字母、数字、点、下划线与连字符，以字母或数字开头，最长 64 字符。`,
		);
	}

	const root = join(dir, name);
	await mkdir(root, { recursive: true });

	const contract = loadContract();
	await writeFile(
		join(root, 'plugin.json'),
		`${JSON.stringify(
			{
				name,
				version: '0.1.0',
				protocol_version: contract.protocol_version,
				description: '',
				author: '',
				entry: 'index.js',
				hooks: [knownHooks()[0]],
				capabilities: [],
			},
			null,
			'\t',
		)}\n`,
	);

	await writeFile(join(root, 'index.js'), PLUGIN_TEMPLATE(name));
	await writeFile(join(root, 'README.md'), README_TEMPLATE(name));

	return root;
}

/** 插件入口模板。协议读写全在这里，作者只写 handler。 */
function PLUGIN_TEMPLATE(name: string): string {
	return `// ${name} — Feed Chamber 插件入口。
//
// 站点以 \`node index.js\` 拉起本进程，通过 stdin/stdout 上的 NDJSON 帧通信：
//   { "id": 7, "method": "hook.post.created", "params": { ... } }   宿主 → 插件
//   { "id": 7, "result": { ... } }                                   插件 → 宿主
//   { "id": 1000001, "method": "api.posts.addTag", "params": { ... } }  插件 → 宿主
//
// 不要 import 任何 @feedchamber/* 包：插件产物必须零框架依赖。

const pending = new Map();
let nextId = 1_000_000;

/** 调用宿主 API 并等待结果。方法名与参数见本工程的 API.md。 */
function call(method, params) {
	const id = nextId++;
	return new Promise((resolve, reject) => {
		pending.set(id, { resolve, reject });
		write({ id, method, params });
	});
}

function write(frame) {
	process.stdout.write(JSON.stringify(frame) + '\\n');
}

function reply(id, result) {
	write({ id, result });
}

function replyError(id, message) {
	write({ id, error: { message } });
}

// ── 钩子实现 ────────────────────────────────────────────────
// 键必须是 plugin.json 里 hooks 声明过的钩子名。

const hooks = {
	'${knownHooks()[0]}': async (params) => {
		// params 是事件的 payload（如 { post_id, title, space_id }）。
		// 需要写数据时调宿主 API，例如：
		//   await call('api.posts.addTag', { post_id: params.post_id, tag: 'auto' });
		return { ok: true, saw: params.post_id ?? null };
	},
};

// ── 帧分发 ──────────────────────────────────────────────────

let buffer = '';

process.stdin.setEncoding('utf8');
process.stdin.on('data', (chunk) => {
	buffer += chunk;
	let i;
	while ((i = buffer.indexOf('\\n')) >= 0) {
		const line = buffer.slice(0, i);
		buffer = buffer.slice(i + 1);
		if (!line.trim()) continue;
		dispatch(line);
	}
});

function dispatch(line) {
	let frame;
	try {
		frame = JSON.parse(line);
	} catch {
		return; // 坏帧跳过，不拆连接
	}

	// 无 method = 响应。按 id 回到等待者。
	if (!frame.method) {
		const waiter = pending.get(frame.id);
		if (waiter) {
			pending.delete(frame.id);
			if (frame.error) waiter.reject(new Error(frame.error.message));
			else waiter.resolve(frame.result);
		}
		return;
	}

	// 有 method = 宿主请求。
	const hookName = frame.method.startsWith('hook.') ? frame.method.slice(5) : null;
	const handler = hookName ? hooks[hookName] : null;

	if (!handler) {
		replyError(frame.id, 'unknown method: ' + frame.method);
		return;
	}

	Promise.resolve()
		.then(() => handler(frame.params ?? {}))
		.then((result) => reply(frame.id, result))
		.catch((err) => replyError(frame.id, err.message));
}

process.on('SIGTERM', () => process.exit(0));
`;
}

function README_TEMPLATE(name: string): string {
	const contract = loadContract();
	const hookList = contract.hooks.map((h) => `\`${h.name}\``).join(' ');
	const capList = knownCapabilities()
		.map((c) => `\`${c}\``)
		.join(' ');
	const apiRows = contract.apis
		.map((a) => `| \`${a.method}\` | \`${a.capability}\` | ${a.write ? '写' : '读'} |`)
		.join('\n');

	return `# ${name}

Feed Chamber 插件。

## 结构

- \`plugin.json\` — 插件清单：协议版本、订阅的钩子、申请的能力。
- \`index.js\` — 入口。\`hooks\` 对象里每个键是钩子名，值是处理函数。

## 开发

\`\`\`bash
fbp dev                  # 启动本地 mock 宿主，手动触发一次钩子
fbp dev --hook <name>    # 指定要触发的钩子
\`\`\`

mock 宿主会按契约校验 manifest 与 capability（调了没申请的 API 直接报错），
但宿主 API 返回的是固定假数据——**本地跑通不等于线上语义正确**。

## 钩子

在 \`plugin.json\` 的 \`hooks\` 里声明，然后实现 \`hooks['<名>']\`。当前支持：

${hookList}

\`comment.created\` 在传输层对应事件 \`content.created\`（站点内部命名，插件侧不用关心）。
\`cron.daily\` 由站点每日定时触发，没有事件源。

## 能力

在 \`plugin.json\` 的 \`capabilities\` 里申请，宿主在安装时展示给管理员。
未申请的能力调用会被拒绝。可用能力：

${capList}

## 宿主 API

| 方法 | 所需能力 | 类型 |
|------|----------|------|
${apiRows}

## 打包

\`\`\`bash
fbp build        # 产出 <name>-<version>.tgz
\`\`\`
`;
}
