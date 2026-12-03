import { getAdapter } from './adapter';
import { clearAuthTokens, isAuthenticated, redirectToLogin, tryRefreshToken } from './auth';
import { ApiError, AuthError, HttpError, NetworkError } from './errors';
import type { ApiResponse, PaginatedResponse } from './types';

let BASE = '/api/v1';

/** Override the API base URL (e.g. for SSR where relative URLs fail in Node.js fetch). */
export function setApiBaseUrl(url: string) {
	BASE = url;
}

/** Get the current API base URL. Used by auth.ts for refresh URL construction. */
export function getApiBase(): string {
	return BASE;
}

/**
 * 默认超时。3s 对绝大多数读写够用，但对**同步执行长任务**的端点不够：
 * 插件安装要 git clone + npm install（后端各 120s 上限），用默认值会让前端
 * 必然先报 "Request timed out"，而后端其实还在装——用户看到失败、实际成功，
 * 刷新后插件又出现了。这类端点必须显式声明自己的预算。
 */
const DEFAULT_TIMEOUT_MS = 3000;

/** 单次请求的选项。 */
export interface RequestOptions {
	/** 覆盖本次请求的超时（毫秒）。仅用于已知耗时长的端点。 */
	timeoutMs?: number;
}

async function fetchWithTimeout(
	url: string,
	options: RequestInit = {},
	timeoutMs = DEFAULT_TIMEOUT_MS,
): Promise<Response> {
	const controller = new AbortController();
	const timeoutId = setTimeout(() => controller.abort(), timeoutMs);
	const existingSignal = options.signal;
	if (existingSignal) {
		existingSignal.addEventListener('abort', () => controller.abort(), { once: true });
	}
	try {
		return await fetch(url, { ...options, signal: controller.signal });
	} finally {
		clearTimeout(timeoutId);
	}
}

async function authFetch(path: string, options: RequestInit, timeoutMs = DEFAULT_TIMEOUT_MS): Promise<Response> {
	const adapter = getAdapter();
	const isFormData = typeof FormData !== 'undefined' && options.body instanceof FormData;
	const headers: Record<string, string> = {
		...(isFormData ? {} : { 'Content-Type': 'application/json' }),
		...(options.headers as Record<string, string>),
	};

	const isSSR = adapter.isSSR();

	// BASE is relative ('/api/v1') in the browser, where the dev/proxy layer routes
	// it to the backend, and absolute on the server, where `setApiBaseUrl` is called
	// once at boot because Node fetch cannot resolve a relative URL.
	const url = `${BASE}${path}`;

	// Node.js fetch has no cookie jar, so the incoming request's cookies must be
	// forwarded explicitly to keep the HttpOnly session credential attached.
	if (isSSR) {
		const ssrCookie = await adapter.getSsrCookie();
		if (ssrCookie) headers.cookie = ssrCookie;

		// Same reasoning for the correlation id: nginx assigned one to the SSR
		// request that is rendering this page, so pass it on and let the backend
		// reuse it as the trace id. Without this the SSR render and the API call it
		// triggers log two unrelated ids and cannot be joined.
		const requestId = await adapter.getSsrRequestId();
		if (requestId) headers['X-Request-ID'] = requestId;
	}

	const fetchOpts: RequestInit = {
		...options,
		headers,
		credentials: adapter.fetchCredentials(),
	};

	let res: Response;
	try {
		res = await fetchWithTimeout(url, fetchOpts, timeoutMs);
	} catch (err) {
		if (err instanceof DOMException && err.name === 'AbortError') {
			throw new NetworkError(`Request timed out: ${path}`);
		}
		throw new NetworkError(err instanceof Error ? err.message : 'Network request failed');
	}

	const isAuthEndpoint = path.startsWith('/auth/');

	if (res.status === 401 && !isAuthEndpoint) {
		const refreshed = await tryRefreshToken();
		if (refreshed) {
			// Both browser and SSR forward cookies automatically via credentials: 'include'.
			// New HttpOnly cookie already set by server Set-Cookie; just retry.
			try {
				res = await fetchWithTimeout(url, { ...fetchOpts, headers }, timeoutMs);
			} catch (err) {
				if (err instanceof DOMException && err.name === 'AbortError') {
					throw new NetworkError(`Request timed out: ${path}`);
				}
				throw new NetworkError(err instanceof Error ? err.message : 'Network request failed');
			}
		}
		if (res.status === 401) {
			/*
			 * 只有「已登录但会话已过期」才整页跳登录。匿名访客收到 401 属于正常
			 * （公开页上挂的 /user/profile、通知数等接口本就会 401），此时不能把
			 * 用户踢出公开页面——否则 post_auth_required=false 的 timeline/详情页
			 * 一进来就被硬跳 /login（登录墙分层的核心承诺被这一行推翻）。
			 * 匿名 401 只清空本地态并抛 AuthError，由调用方自行降级为「未登录」。
			 */
			const wasAuthed = isAuthenticated();
			clearAuthTokens();
			if (wasAuthed) redirectToLogin();
			throw new AuthError();
		}
	}

	if (!res.ok) {
		const body = await res.json().catch(() => null);
		throw new HttpError(res.status, body?.msg || `HTTP ${res.status}: ${res.statusText}`);
	}

	return res;
}

async function request<T>(path: string, options: RequestInit = {}, opts: RequestOptions = {}): Promise<T> {
	const res = await authFetch(path, options, opts.timeoutMs);
	const json: ApiResponse<T> = await res.json();

	if (json.code !== 0 && json.code !== 200) {
		throw new ApiError(json.code, json.msg || 'request failed');
	}
	return json.data as T;
}

async function requestPaginated<T>(
	path: string,
	options: RequestInit = {},
	opts: RequestOptions = {},
): Promise<{ data: T; total: number }> {
	const res = await authFetch(path, options, opts.timeoutMs);
	const json: PaginatedResponse<T> = await res.json();

	if (json.code !== 0 && json.code !== 200) {
		throw new ApiError(json.code, json.msg || 'request failed');
	}
	if (!json.data) {
		throw new ApiError(json.code, 'response data is null');
	}
	return {
		data: json.data.items as T,
		total: json.data.total,
	};
}

export function get<T>(path: string): Promise<T> {
	return request<T>(path, { method: 'GET' });
}

export function post<T>(path: string, body?: unknown, opts?: RequestOptions): Promise<T> {
	return request<T>(
		path,
		{
			method: 'POST',
			body: body !== undefined ? JSON.stringify(body) : undefined,
		},
		opts,
	);
}

/**
 * 供「同步执行长任务」的端点使用（插件 install / preview / rollback）。
 *
 * 单独开一个入口而不是给 `post` 传参：调用点必须一眼看出这条请求**不受**
 * 默认 3s 预算约束，否则下一个人会以为它和普通写接口一样快。
 */
export const LONG_RUNNING_TIMEOUT_MS = 300_000;

export function postLongRunning<T>(path: string, body?: unknown): Promise<T> {
	return post<T>(path, body, { timeoutMs: LONG_RUNNING_TIMEOUT_MS });
}

export async function postBlob(path: string, body?: unknown): Promise<Blob> {
	const res = await authFetch(path, {
		method: 'POST',
		body: body !== undefined ? JSON.stringify(body) : undefined,
	});
	return res.blob();
}

export function put<T>(path: string, body?: unknown): Promise<T> {
	return request<T>(path, {
		method: 'PUT',
		body: body !== undefined ? JSON.stringify(body) : undefined,
	});
}

export function patch<T>(path: string, body?: unknown): Promise<T> {
	return request<T>(path, {
		method: 'PATCH',
		body: body !== undefined ? JSON.stringify(body) : undefined,
	});
}

export function del<T>(path: string, body?: unknown): Promise<T> {
	return request<T>(path, {
		method: 'DELETE',
		body: body !== undefined ? JSON.stringify(body) : undefined,
	});
}

export function postPaginated<T>(path: string, body?: unknown): Promise<{ data: T; total: number }> {
	return requestPaginated<T>(path, {
		method: 'POST',
		body: body !== undefined ? JSON.stringify(body) : undefined,
	});
}

export function postForm<T>(path: string, form: FormData): Promise<T> {
	// Let the browser set Content-Type automatically (multipart/form-data with boundary).
	// Do NOT pass Content-Type: application/json — FormData requires multipart.
	return request<T>(path, { method: 'POST', body: form, headers: {} as Record<string, string> });
}
