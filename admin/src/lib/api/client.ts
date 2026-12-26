export class ApiError extends Error {
	constructor(
		public status: number,
		message: string
	) {
		super(message);
	}
}

export interface SessionCreds {
	server: string;
	token: string;
}

let getCreds: () => SessionCreds = () => ({ server: '', token: '' });
let onUnauthorized: () => void = () => {};

export function configureApi(credsFn: () => SessionCreds, unauthFn: () => void) {
	getCreds = credsFn;
	onUnauthorized = unauthFn;
}

export function apiUrl(path: string): string {
	const { server } = getCreds();
	const base = server.replace(/\/+$/, '');
	return `${base}${path.startsWith('/') ? path : '/' + path}`;
}

export function authToken(): string {
	return getCreds().token;
}

export async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
	const { token } = getCreds();
	const headers: Record<string, string> = {};
	if (token) headers['Authorization'] = `Bearer ${token}`;
	if (body !== undefined) headers['Content-Type'] = 'application/json';

	const res = await fetch(apiUrl(path), {
		method,
		headers,
		body: body !== undefined ? JSON.stringify(body) : undefined
	});

	if (res.status === 401) {
		if (path === '/login') {
			throw new ApiError(401, 'Invalid username or password');
		}
		onUnauthorized();
		throw new ApiError(401, 'Session expired');
	}
	if (!res.ok) {
		const txt = (await res.text()).trim();
		throw new ApiError(res.status, txt || `HTTP ${res.status}`);
	}
	if (res.status === 204) return undefined as T;
	const ct = res.headers.get('content-type') || '';
	if (ct.includes('application/json')) {
		return (await res.json()) as T;
	}
	const text = await res.text();
	return (text ? text : undefined) as T;
}

export async function fetchBlob(path: string): Promise<Blob> {
	const { token } = getCreds();
	const headers: Record<string, string> = {};
	if (token) headers['Authorization'] = `Bearer ${token}`;
	const res = await fetch(apiUrl(path), { headers });
	if (!res.ok) throw new ApiError(res.status, await res.text());
	return res.blob();
}

export const api = {
	get: <T>(path: string) => request<T>('GET', path),
	post: <T>(path: string, body?: unknown) => request<T>('POST', path, body),
	put: <T>(path: string, body?: unknown) => request<T>('PUT', path, body),
	del: <T = void>(path: string) => request<T>('DELETE', path),
	blob: fetchBlob
};
