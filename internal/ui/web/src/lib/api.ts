// Thin client for the capibox REST API. Every mutation sends the
// X-Requested-With header the server requires for cookie sessions.
import { i18n, t } from '#lib/i18n/index.svelte.js';
import { said } from '#lib/i18n/said.js';
import { failures } from '#lib/failures.svelte.js';

export class ApiError extends Error {
	constructor(public status: number, public code: string, message: string, public field?: string, public body?: any, public method = '', public path = '') {
		super(message);
	}
}

/** What an answer that failed says, for a person, in their language. */
export function refusal(data: any, res: Response): string {
	const e = data?.error ?? {};
	// The server is about to restart for an update.
	if (e.code === 'restarting') return t('error.restarting');
	return said(e.message ?? res.statusText, e.field, i18n.locale);
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
	let res: Response;
	try {
		res = await fetch('/api/v1' + path, {
			method,
			credentials: 'same-origin',
			headers: { 'Content-Type': 'application/json', 'X-Requested-With': 'capibox' },
			body: body === undefined ? undefined : JSON.stringify(body)
		});
	} catch {
		// No answer at all: the network, or a server that is down.
		throw new ApiError(0, 'offline', t('error.offline'), undefined, undefined, method, path);
	}
	if (method === 'GET' && res.ok) failures.answered(path);
	if (res.status === 204) return undefined as T;
	const data = await res.json().catch(() => ({}));
	if (!res.ok) {
		const e = data?.error ?? {};
		if (res.status === 401 && !path.startsWith('/auth/login') && !path.startsWith('/setup')) {
			if (!location.pathname.startsWith('/login') && !location.pathname.startsWith('/setup')) {
				location.href = '/login?next=' + encodeURIComponent(location.pathname + location.search);
			}
		}
		throw new ApiError(res.status, e.code ?? 'error', refusal(data, res), e.field, data, method, path);
	}
	return data as T;
}

export const api = {
	get: <T>(p: string) => request<T>('GET', p),
	post: <T>(p: string, b: unknown = {}) => request<T>('POST', p, b),
	put: <T>(p: string, b: unknown) => request<T>('PUT', p, b),
	patch: <T>(p: string, b: unknown) => request<T>('PATCH', p, b),
	del: <T>(p: string) => request<T>('DELETE', p)
};
