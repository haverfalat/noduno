import { ApiError, apiUrl, authToken } from './client';

export type SessionKind =
	| 'screen'
	| 'rdp'
	| 'terminal'
	| 'files'
	| 'camera'
	| 'audio'
	| 'sysmgmt'
	| 'port_forward'
	| 'vpn_routes';

export class RemoteSession {
	private ws: WebSocket;
	private listeners: ((msg: Record<string, unknown>) => void)[] = [];
	private binaryListeners: ((buf: ArrayBuffer) => void)[] = [];
	private closeListeners: (() => void)[] = [];
	private openPromise: Promise<void>;

	constructor(url: string, webKey?: string, signal?: AbortSignal) {
		const protos = webKey ? ['noduno-json', `noduno-key.${webKey}`] : ['noduno-json'];
		this.ws = new WebSocket(url, protos);
		this.ws.binaryType = 'arraybuffer';
		this.openPromise = new Promise((resolve, reject) => {
			const abort = () => this.close();
			const timer = setTimeout(() => {
				reject(new Error('WebSocket connection timed out'));
				this.close();
			}, 30000);
			signal?.addEventListener('abort', abort, { once: true });
			const cleanup = () => {
				clearTimeout(timer);
				signal?.removeEventListener('abort', abort);
			};
			this.ws.onopen = () => { cleanup(); resolve(); };
			this.ws.addEventListener('close', () => {
				cleanup();
				reject(new Error('WebSocket closed before connecting'));
			}, { once: true });
			this.ws.onerror = () => reject(new Error('WebSocket connection failed'));
		});
		this.ws.onmessage = (ev) => {
			if (ev.data instanceof ArrayBuffer) {
				for (const fn of this.binaryListeners) fn(ev.data);
				return;
			}
			if (typeof ev.data !== 'string' || !ev.data) return;
			try {
				const parsed = JSON.parse(ev.data) as Record<string, unknown>;
				for (const fn of this.listeners) fn(parsed);
			} catch {
				// ignore malformed frames
			}
		};
		this.ws.onclose = () => {
			for (const fn of this.closeListeners) fn();
		};
	}

	ready(): Promise<void> {
		return this.openPromise;
	}

	onMessage(fn: (msg: Record<string, unknown>) => void): () => void {
		this.listeners.push(fn);
		return () => {
			this.listeners = this.listeners.filter((l) => l !== fn);
		};
	}

	onBinary(fn: (buf: ArrayBuffer) => void): () => void {
		this.binaryListeners.push(fn);
		return () => {
			this.binaryListeners = this.binaryListeners.filter((l) => l !== fn);
		};
	}

	onClose(fn: () => void): () => void {
		this.closeListeners.push(fn);
		return () => {
			this.closeListeners = this.closeListeners.filter((l) => l !== fn);
		};
	}

	send(frame: Record<string, unknown>) {
		if (this.ws.readyState === WebSocket.OPEN) {
			this.ws.send(JSON.stringify(frame));
		}
	}

	sendBinary(buf: ArrayBuffer | Uint8Array) {
		if (this.ws.readyState === WebSocket.OPEN) {
			this.ws.send(buf);
		}
	}

	close() {
		try {
			this.ws.close();
		} catch {
			// ignore
		}
	}
}

export async function openSession(deviceId: number, kind: SessionKind, signal?: AbortSignal): Promise<RemoteSession> {
	const token = authToken();
	const headers: Record<string, string> = { 'Content-Type': 'application/json' };
	if (token) headers['Authorization'] = `Bearer ${token}`;
	const res = await fetch(apiUrl(`/web/devices/${deviceId}/sessions`), {
		method: 'POST',
		headers,
		signal,
		body: JSON.stringify(kind)
	});
	if (!res.ok) {
		const txt = (await res.text()).trim();
		throw new ApiError(res.status, txt || `HTTP ${res.status}`);
	}
	const webKey = res.headers.get('X-Noduno-Web-Key') || undefined;
	const ticket = (await res.json()) as string | { ID?: string; id?: string };
	const sessionId = typeof ticket === 'string' ? ticket : (ticket.ID || ticket.id || '');
	if (!sessionId) throw new Error('Server returned empty session ticket');
	const httpUrl = apiUrl(`/web/sessions/${encodeURIComponent(sessionId)}`);
	const wsUrl = httpUrl.replace(/^http:/i, 'ws:').replace(/^https:/i, 'wss:');
	signal?.throwIfAborted();
	const session = new RemoteSession(wsUrl, webKey, signal);
	await session.ready();
	return session;
}

export async function openRawPortForwardSocket(
	deviceId: number,
	remoteHost: string,
	remotePort: number
): Promise<WebSocket> {
	const token = authToken();
	const headers: Record<string, string> = { 'Content-Type': 'application/json' };
	if (token) headers['Authorization'] = `Bearer ${token}`;
	const res = await fetch(apiUrl(`/web/devices/${deviceId}/sessions`), {
		method: 'POST',
		headers,
		body: JSON.stringify('port_forward')
	});
	if (!res.ok) {
		const txt = (await res.text()).trim();
		throw new ApiError(res.status, txt || `HTTP ${res.status}`);
	}
	const webKey = res.headers.get('X-Noduno-Web-Key') || undefined;
	const ticket = (await res.json()) as string | { ID?: string; id?: string };
	const sessionId = typeof ticket === 'string' ? ticket : (ticket.ID || ticket.id || '');
	if (!sessionId) throw new Error('Server returned empty session ticket');
	const httpUrl = apiUrl(`/web/sessions/${encodeURIComponent(sessionId)}`);
	const wsUrl = httpUrl.replace(/^http:/i, 'ws:').replace(/^https:/i, 'wss:');
	const protos = webKey ? ['noduno-json', `noduno-key.${webKey}`] : ['noduno-json'];
	const ws = new WebSocket(wsUrl, protos);
	ws.binaryType = 'arraybuffer';

	await new Promise<void>((resolve, reject) => {
		const timer = setTimeout(() => {
			try { ws.close(); } catch { /* ignore */ }
			reject(new Error('VNC tunnel timed out waiting for remote host'));
		}, 15000);
		ws.onopen = () => {
			ws.send(JSON.stringify({ kind: 'open', host: remoteHost || '127.0.0.1', port: remotePort }));
		};
		ws.onerror = () => {
			clearTimeout(timer);
			reject(new Error('WebSocket connection failed'));
		};
		ws.onclose = () => {
			clearTimeout(timer);
			reject(new Error('VNC tunnel closed before ready'));
		};
		ws.onmessage = (ev) => {
			if (typeof ev.data !== 'string') return;
			try {
				const msg = JSON.parse(ev.data) as { kind?: string; error?: string };
				if (msg.kind === 'ready') {
					clearTimeout(timer);
					ws.onmessage = null;
					ws.onerror = null;
					ws.onclose = null;
					resolve();
				} else if (msg.kind === 'error') {
					clearTimeout(timer);
					try { ws.close(); } catch { /* ignore */ }
					reject(new Error(msg.error || 'Failed to connect to remote VNC port'));
				}
			} catch {
				// ignore
			}
		};
	});
	return ws;
}

export async function sysMgmtCall<T = Record<string, unknown>>(
	deviceId: number,
	frame: Record<string, unknown>,
	timeoutMs = 20000
): Promise<T> {
	const session = await openSession(deviceId, 'sysmgmt');
	const id = crypto.randomUUID ? crypto.randomUUID() : String(Date.now());
	try {
		return await new Promise<T>((resolve, reject) => {
			const timer = setTimeout(() => reject(new Error('SysMgmt request timed out')), timeoutMs);
			const offMsg = session.onMessage((msg) => {
				if (msg.id && msg.id !== id) return;
				clearTimeout(timer);
				offMsg();
				if (typeof msg.error === 'string' && msg.error) {
					reject(new Error(msg.error));
				} else {
					resolve(msg as T);
				}
			});
			session.onClose(() => {
				clearTimeout(timer);
				reject(new Error('Session closed before response'));
			});
			session.send({ ...frame, id });
		});
	} finally {
		session.close();
	}
}
