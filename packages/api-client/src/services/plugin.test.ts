import { beforeEach, describe, expect, it, vi } from 'vitest';
import { post, postLongRunning } from '../client';
import { PermissionCode } from '../constants';
import { pluginService } from './plugin';

vi.mock('../client', () => ({ post: vi.fn(), postLongRunning: vi.fn() }));

const postMock = vi.mocked(post);
const longMock = vi.mocked(postLongRunning);

beforeEach(() => {
	postMock.mockReset();
	longMock.mockReset();
});

describe('pluginService v2 contract', () => {
	it('list() reads the plugin list', () => {
		pluginService.list();
		expect(postMock).toHaveBeenCalledWith('/admin/plugins/list', {});
	});

	it('listSources() calls post with the sources/list URL and an empty body', () => {
		pluginService.listSources();
		expect(postMock).toHaveBeenCalledWith('/admin/plugins/sources/list', {});
	});

	it('createSource(body) posts to sources/create with the exact body', () => {
		const body = { name: 'official', kind: 'git', url: 'https://example.com/plugins.git' };
		pluginService.createSource(body);
		expect(postMock).toHaveBeenCalledWith('/admin/plugins/sources/create', body);
	});

	it('approveSource(id) posts to sources/{id}/approve with an empty body', () => {
		pluginService.approveSource('src-1');
		expect(postMock).toHaveBeenCalledWith('/admin/plugins/sources/src-1/approve', {});
	});

	it('rejectSource(id) posts to sources/{id}/reject with an empty body', () => {
		pluginService.rejectSource('src-1');
		expect(postMock).toHaveBeenCalledWith('/admin/plugins/sources/src-1/reject', {});
	});

	// 安装会同步执行 git clone + npm install（各 120s 上限），必须走长任务入口：
	// 用默认 3s 预算的话前端必然先报超时，而后端其实还在装。
	it('install(input) uses the long-running entry (not the 3s default budget)', () => {
		const input = { plugin_id: 'x', source_id: 'y', manifest: '{}' };
		pluginService.install(input);
		expect(longMock).toHaveBeenCalledWith('/admin/plugins/install', input);
		expect(postMock).not.toHaveBeenCalled();
	});

	it('install(input) forwards the optional dir when provided', () => {
		const input = { plugin_id: 'x', source_id: 'y', manifest: '{}', dir: '/srv/plugins/x' };
		pluginService.install(input);
		expect(longMock).toHaveBeenCalledWith('/admin/plugins/install', input);
	});

	it('uninstall(id) posts to {id}/uninstall with an empty body', () => {
		pluginService.uninstall('x');
		expect(postMock).toHaveBeenCalledWith('/admin/plugins/x/uninstall', {});
	});

	it('listInstalls() calls post with the installs/list URL and an empty body', () => {
		pluginService.listInstalls();
		expect(postMock).toHaveBeenCalledWith('/admin/plugins/installs/list', {});
	});

	// 元数据编辑不再携带 enabled：启停唯一入口是 setEnabled。
	it('update(id, body) posts metadata only, never enabled', () => {
		pluginService.update('x', { name: 'demo', version: '1.0.0', settings: '{}' });
		const [, body] = postMock.mock.calls[0] as [string, Record<string, unknown>];
		expect(body).toMatchObject({ id: 'x', name: 'demo' });
		expect(body).not.toHaveProperty('enabled');
	});

	it('setEnabled(id, enabled) posts to {id}/status', () => {
		pluginService.setEnabled('x', false);
		expect(postMock).toHaveBeenCalledWith('/admin/plugins/x/status', { enabled: false });
	});

	it('delete(id) posts to {id}/delete with an empty body', () => {
		pluginService.delete('x');
		expect(postMock).toHaveBeenCalledWith('/admin/plugins/x/delete', {});
	});

	// 预览同样会临时拉一次代码读 package.json，也是长任务。
	it('preview(input) uses the long-running entry', () => {
		const input = { plugin_id: 'x', source_id: 'y', manifest: '{}' };
		pluginService.preview(input);
		expect(longMock).toHaveBeenCalledWith('/admin/plugins/preview', input);
	});

	it('preview(input) forwards the optional dir when provided', () => {
		const input = { plugin_id: 'x', source_id: 'y', manifest: '{}', dir: '/srv/plugins/x' };
		pluginService.preview(input);
		expect(longMock).toHaveBeenCalledWith('/admin/plugins/preview', input);
	});

	it('listVersions(pluginId) posts { plugin_id } to versions/list', () => {
		pluginService.listVersions('x');
		expect(postMock).toHaveBeenCalledWith('/admin/plugins/versions/list', { plugin_id: 'x' });
	});

	it('rollback(id, versionId) uses the long-running entry', () => {
		pluginService.rollback('x', 'v-1');
		expect(longMock).toHaveBeenCalledWith('/admin/plugins/x/rollback', { version_id: 'v-1' });
	});
});

describe('plugin permission codes', () => {
	it('PLUGIN_READ equals plugin:read', () => {
		expect(PermissionCode.PLUGIN_READ).toBe('plugin:read');
	});

	it('PLUGIN_MANAGE equals plugin:manage', () => {
		expect(PermissionCode.PLUGIN_MANAGE).toBe('plugin:manage');
	});
});
