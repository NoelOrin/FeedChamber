import { execFile } from 'node:child_process';
import { readFile, stat } from 'node:fs/promises';
import { join } from 'node:path';
import { promisify } from 'node:util';
import { validateManifest } from '../contract';

const exec = promisify(execFile);

export interface BuildOptions {
	dir: string;
}

/**
 * 打包插件为 tar.gz。
 *
 * 只打 `plugin.json` + 入口 + 源码目录，**排除** `node_modules` 与测试文件：
 * 依赖由站点在安装时按 package.json 自行安装（安装流程有超时与清理窗口），
 * 把 node_modules 塞进包里会让产物随依赖膨胀，且与站点的依赖树冲突。
 *
 * 打包前按契约全量校验 manifest：一个必然被站点拒收的包不该在本地被打出来。
 * 此前只检查 name/version/entry 存在，连 protocol_version 都不看。
 */
export async function buildPlugin({ dir }: BuildOptions): Promise<void> {
	const manifestPath = join(dir, 'plugin.json');
	const raw = await readFile(manifestPath, 'utf8').catch(() => null);
	if (!raw) {
		console.error('找不到 plugin.json。请在插件目录里运行，或先 fbp init。');
		process.exitCode = 1;
		return;
	}

	let manifestRaw: unknown;
	try {
		manifestRaw = JSON.parse(raw);
	} catch (err) {
		console.error('plugin.json 不是合法 JSON:', err instanceof Error ? err.message : err);
		process.exitCode = 1;
		return;
	}

	const check = validateManifest(manifestRaw);
	for (const w of check.warnings) console.warn('警告:', w);
	if (check.errors.length > 0) {
		for (const e of check.errors) console.error('错误:', e);
		console.error('manifest 未通过校验，已中止打包（站点会拒收这样的包）。');
		process.exitCode = 1;
		return;
	}

	const manifest = manifestRaw as { name: string; version: string; entry?: string };
	const entry = manifest.entry ?? 'index.js';
	const entryStat = await stat(join(dir, entry)).catch(() => null);
	if (!entryStat) {
		console.error(`入口文件 ${entry} 不存在（plugin.json 的 entry 指向它）。`);
		process.exitCode = 1;
		return;
	}

	const out = `${manifest.name}-${manifest.version}.tgz`;

	// 用 tar 排除 node_modules 与常见开发产物。--exclude 是 tar 的标准选项，
	// 各平台 GNU tar / bsdtar 都支持。
	const args = ['-czf', out, '--exclude=node_modules', '--exclude=*.tgz', '--exclude=.git', '--exclude=*.test.js', '.'];

	try {
		await exec('tar', args, { cwd: dir });
		console.log(`已生成 ${join(dir, out)}`);
	} catch (err) {
		console.error('打包失败:', err instanceof Error ? err.message : err);
		process.exitCode = 1;
	}
}
