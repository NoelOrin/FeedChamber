// hello-slot — 示例插件：订阅 post.created，给新帖打标签，并在侧边栏写一条插槽。
//
// 这份工程是**验收样例**，不是脚手架模板（模板由 `fbp init` 生成）。
// 它刻意覆盖三条最容易写错的链路：
//   1. 钩子 → 宿主 API 的调用（需要 posts:write / slots:write 两项能力）；
//   2. KV 状态（需要 kv:read + kv:write，两者互不蕴含）；
//   3. 失败处理（宿主拒绝时不能让进程崩掉，否则会进 1s→2s→4s 退避重启）。
//
// 协议：stdin/stdout 上的 NDJSON，一行一帧；方向只看有没有 method。

const pending = new Map();
let nextId = 1_000_000;

function write(frame) {
	process.stdout.write(`${JSON.stringify(frame)}\n`);
}

function call(method, params) {
	const id = nextId++;
	return new Promise((resolve, reject) => {
		pending.set(id, { resolve, reject });
		write({ id, method, params });
	});
}

function reply(id, result) {
	write({ id, result });
}

function replyError(id, message) {
	write({ id, error: { message } });
}

// ── 钩子实现 ────────────────────────────────────────────────

const hooks = {
	// 新帖发布：打一个 auto 标签，并把计数写进插件自己的 KV 命名空间。
	'post.created': async (params) => {
		const postId = params.post_id;
		if (!postId) return { ok: false, reason: 'no post_id' };

		await call('api.posts.addTag', { post_id: postId, tag: 'auto' });

		const raw = await call('api.kv.get', { key: 'seen_count' });
		const seen = Number.parseInt(raw?.value ?? '0', 10) || 0;
		await call('api.kv.set', { key: 'seen_count', value: String(seen + 1) });

		// 把最近一条写进侧边栏插槽（site.sidebar 由站点渲染）。
		await call('api.slots.set', {
			slot: 'sidebar',
			kind: 'text',
			props: { text: `已自动标记 ${seen + 1} 篇` },
			sort: 10,
		});

		return { ok: true, seen: seen + 1 };
	},

	// 每日定时：没有任何事件源，由站点 ticker 直接触发。
	'cron.daily': async () => ({ ok: true, at: new Date().toISOString() }),
};

// ── 帧分发 ──────────────────────────────────────────────────

let buffer = '';
process.stdin.setEncoding('utf8');
process.stdin.on('data', (chunk) => {
	buffer += chunk;
	for (;;) {
		const i = buffer.indexOf('\n');
		if (i < 0) break;
		const line = buffer.slice(0, i);
		buffer = buffer.slice(i + 1);
		if (line.trim()) dispatch(line);
	}
});

function dispatch(line) {
	let frame;
	try {
		frame = JSON.parse(line);
	} catch {
		return; // 坏帧跳过：插件自己的 console.log 也走 stdout，不能因此断连
	}

	// 无 method = 宿主回给我们的响应。
	if (!frame.method) {
		const waiter = pending.get(frame.id);
		if (waiter) {
			pending.delete(frame.id);
			if (frame.error) waiter.reject(new Error(frame.error.message));
			else waiter.resolve(frame.result);
		}
		return;
	}

	const name = frame.method.startsWith('hook.') ? frame.method.slice(5) : null;
	const handler = name ? hooks[name] : null;
	if (!handler) {
		replyError(frame.id, `unknown method: ${frame.method}`);
		return;
	}

	Promise.resolve()
		.then(() => handler(frame.params ?? {}))
		.then((result) => reply(frame.id, result))
		.catch((err) => replyError(frame.id, err instanceof Error ? err.message : String(err)));
}

process.on('SIGTERM', () => process.exit(0));
