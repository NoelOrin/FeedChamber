import { spawn } from 'node:child_process';
import { readFile } from 'node:fs/promises';
import { join } from 'node:path';
import { capabilityOfAPI, validateManifest } from '../contract';

export interface DevOptions {
	dir: string;
	/** mock 模式下自动触发一次钩子，便于验证。 */
	hook?: string;
}

/**
 * 本地开发：启动内置 mock 宿主并拉起插件。
 *
 * mock 宿主**刻意用同一个协议帧格式**（NDJSON + id 关联），否则「本地能跑、
 * 线上不行」是最难排查的一类问题。它与真宿主的差异只在：不鉴权、宿主 API
 * 返回固定假数据。
 *
 * 2026-12-03 起 mock 会做两件真宿主也在做的事，把「本地全绿、线上被拒」
 * 的两类问题提前暴露：
 *   - **校验 manifest**（未知能力报错、未知钩子警告）；
 *   - **校验 capability**（调了没申请的 API 直接拒绝，与 lookupAPI 同语义）。
 */
export async function devPlugin(opts: DevOptions): Promise<void> {
	const rawManifest = await readFile(join(opts.dir, 'plugin.json'), 'utf8').catch(() => null);
	if (!rawManifest) {
		console.error('找不到 plugin.json。请在插件目录里运行，或先 fbp init。');
		process.exitCode = 1;
		return;
	}

	let manifestRaw: unknown;
	try {
		manifestRaw = JSON.parse(rawManifest);
	} catch (err) {
		console.error('plugin.json 不是合法 JSON:', err instanceof Error ? err.message : err);
		process.exitCode = 1;
		return;
	}

	const check = validateManifest(manifestRaw);
	for (const w of check.warnings) console.warn('[manifest] 警告:', w);
	if (check.errors.length > 0) {
		for (const e of check.errors) console.error('[manifest] 错误:', e);
		process.exitCode = 1;
		return;
	}

	const manifest = manifestRaw as { entry?: string; hooks?: string[]; name: string; capabilities?: string[] };
	const granted = new Set(manifest.capabilities ?? []);
	const entry = manifest.entry ?? 'index.js';
	const hooks = manifest.hooks ?? [];

	console.log(`[mock] 插件 ${manifest.name}，入口 ${entry}，钩子 ${hooks.join(', ') || '(无)'}`);
	console.log(`[mock] 已授予能力 ${[...granted].join(', ') || '(无)'}`);

	const child = spawn(process.execPath, [join(opts.dir, entry)], {
		cwd: opts.dir,
		stdio: ['pipe', 'pipe', 'inherit'],
	});

	let nextId = 1;
	const pending = new Map<number, (frame: { result?: unknown; error?: { message: string } }) => void>();

	child.stdout.setEncoding('utf8');
	let buffer = '';
	child.stdout.on('data', (chunk: string) => {
		buffer += chunk;
		let i = buffer.indexOf('\n');
		while (i >= 0) {
			const line = buffer.slice(0, i);
			buffer = buffer.slice(i + 1);
			if (line.trim()) {
				handleLine(line);
			}
			i = buffer.indexOf('\n');
		}
	});

	function handleLine(line: string) {
		try {
			handleFrame(JSON.parse(line));
		} catch {
			console.error('[mock] 收到坏帧，已跳过:', line.slice(0, 80));
		}
	}

	function handleFrame(frame: {
		id?: number;
		method?: string;
		params?: Record<string, unknown>;
		result?: unknown;
		error?: { message: string };
	}) {
		// 有 method = 插件在调宿主 API。
		if (frame.method) {
			console.log(`[mock] 宿主 API 调用: ${frame.method}`, JSON.stringify(frame.params ?? {}));
			const deny = capabilityDenial(frame.method);
			child.stdin.write(
				JSON.stringify(deny ? { id: frame.id, error: { message: deny } } : { id: frame.id, result: { ok: true } }) +
					'\n',
			);
			return;
		}
		// 无 method = 插件回包。
		const waiter = frame.id !== undefined ? pending.get(frame.id) : undefined;
		if (waiter && frame.id !== undefined) {
			pending.delete(frame.id);
			waiter(frame);
		}
	}

	/**
	 * 复现真宿主 lookupAPI 的 fail-closed 语义：未声明的能力、以及未知方法，
	 * 都必须拿到明确错误，而不是一个永远成功的假结果。
	 */
	function capabilityDenial(method: string): string | undefined {
		const need = capabilityOfAPI().get(method);
		if (!need) return `unknown method: ${method}`;
		if (!granted.has(need)) return `capability denied: 需要 ${need}，请在 plugin.json 的 capabilities 里申请`;
		return undefined;
	}

	function invokeHook(hook: string): Promise<void> {
		const id = nextId++;
		return new Promise((resolve, reject) => {
			pending.set(id, (frame) => {
				if (frame.error) {
					console.error(`[mock] 钩子 ${hook} 返回错误: ${frame.error.message}`);
					reject(new Error(frame.error.message));
					return;
				}
				console.log(`[mock] 钩子 ${hook} 返回:`, JSON.stringify(frame.result ?? null));
				resolve();
			});
			child.stdin.write(
				`${JSON.stringify({ id, method: `hook.${hook}`, params: { post_id: 'dev-post-1', title: 'mock post' } })}\n`,
			);
		});
	}

	const first = opts.hook ?? hooks[0];
	if (first) {
		if (!hooks.includes(first)) {
			// 真宿主只按 manifest 声明的钩子分发：没声明就永远收不到调用。
			console.warn(`[mock] 钩子 ${first} 未在 plugin.json 的 hooks 里声明（真站点不会触发它）`);
		}
		// 给插件一点时间建立 stdin 监听。
		setTimeout(() => {
			invokeHook(first).catch(() => {});
		}, 300);
	}

	const shutdown = () => {
		child.kill('SIGTERM');
		process.exit(0);
	};
	process.on('SIGINT', shutdown);
	process.on('SIGTERM', shutdown);
}
