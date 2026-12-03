import { describe, expect, it } from 'vitest';
import { capabilityOfAPI, knownCapabilities, knownHooks, loadContract, validateManifest } from '../src/contract';

/**
 * 这些测试钉住的是「作者侧工具与后端契约一致」这条接缝。
 *
 * contract.json 由 `go run main.go plugin-contract` 生成。若有人只改了后端
 * 的 knownHooks / knownCapabilities 却没重新导出契约，下面的断言会红——
 * 这正是把三份手抄清单收敛成一份的收益。
 */
describe('plugin contract', () => {
	const contract = loadContract();

	it('包含协议版本与全部三类清单', () => {
		expect(contract.protocol_version).toBe('1');
		expect(contract.hooks.length).toBeGreaterThan(0);
		expect(contract.capabilities.length).toBeGreaterThan(0);
		expect(contract.apis.length).toBeGreaterThan(0);
	});

	it('每个能力都被至少一个宿主 API 使用', () => {
		const used = new Set(contract.apis.map((a) => a.capability));
		for (const cap of knownCapabilities()) {
			expect(used.has(cap), `能力 ${cap} 没有任何 API 使用，安装确认页批准的是不存在的权限`).toBe(true);
		}
	});

	it('每条 API 声明的能力都在能力清单里', () => {
		const known = new Set(knownCapabilities());
		for (const api of contract.apis) {
			expect(known.has(api.capability), `${api.method} 声明了未知能力 ${api.capability}`).toBe(true);
		}
	});

	it('钩子名唯一且不含 post.updated（已删除的钩子）', () => {
		const hooks = knownHooks();
		expect(new Set(hooks).size).toBe(hooks.length);
		expect(hooks).not.toContain('post.updated');
	});

	it('capabilityOfAPI 覆盖全部方法', () => {
		expect(capabilityOfAPI().size).toBe(contract.apis.length);
	});
});

describe('validateManifest', () => {
	const base = {
		name: 'demo',
		version: '1.0.0',
		protocol_version: '1',
		hooks: [knownHooks()[0]],
		capabilities: [] as string[],
	};

	it('合法 manifest 通过', () => {
		const r = validateManifest(base);
		expect(r.errors).toEqual([]);
		expect(r.warnings).toEqual([]);
	});

	it('未知 capability 是错误', () => {
		const r = validateManifest({ ...base, capabilities: ['posts:teleport'] });
		expect(r.errors.join()).toContain('未知 capability');
	});

	it('未知钩子只是警告（后端丢弃而不报错）', () => {
		const r = validateManifest({ ...base, hooks: ['post.teleported'] });
		expect(r.errors).toEqual([]);
		expect(r.warnings.join()).toContain('未知钩子');
	});

	it('protocol_version 不符是错误', () => {
		const r = validateManifest({ ...base, protocol_version: '2' });
		expect(r.errors.join()).toContain('protocol_version');
	});

	it('entry 逃逸目录是错误', () => {
		expect(validateManifest({ ...base, entry: '../../etc/passwd' }).errors.join()).toContain('entry');
		expect(validateManifest({ ...base, entry: '/etc/passwd' }).errors.join()).toContain('entry');
	});

	it('无钩子是错误（插件没有入口）', () => {
		expect(validateManifest({ ...base, hooks: [] }).errors.join()).toContain('hooks');
	});
});
