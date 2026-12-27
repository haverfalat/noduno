import { ApiError, apiUrl, authToken } from './client';
import { decodeBase64, encodeBase64 } from '$lib/media/frames';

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

const PORT_FORWARD_CHUNK_SIZE = 32 * 1024;

export class PortForwardChannel {
	binaryType: BinaryType = 'arraybuffer';
	protocol = '';
	readyState: number = WebSocket.CONNECTING;
	onopen: ((ev: Event) => void) | null = null;
	onmessage: ((ev: { data: ArrayBuffer }) => void) | null = null;
	onclose: ((ev: CloseEvent) => void) | null = null;
	onerror: ((ev: Event) => void) | null = null;

	private ws: WebSocket;
	private timer: ReturnType<typeof setTimeout> | null = null;
	private opened = false;
	private closed = false;

	constructor(wsUrl: string, webKey: string | undefined, remoteHost: string, remotePort: number) {
		const protos = webKey ? ['noduno-json', `noduno-key.${webKey}`] : ['noduno-json'];
		this.ws = new WebSocket(wsUrl, protos);
		this.ws.binaryType = 'arraybuffer';

		this.timer = setTimeout(() => {
			this.fail('VNC tunnel timed out waiting for remote host');
		}, 30000);

		this.ws.onopen = () => {
			if (this.closed) return;
			this.ws.send(JSON.stringify({ kind: 'open', host: remoteHost || '127.0.0.1', port: remotePort }));
		};

		this.ws.onerror = () => {
			this.fail('WebSocket connection failed');
		};

		this.ws.onclose = (ev) => {
			this.clearTimer();
			if (this.closed) return;
			this.closed = true;
			this.readyState = WebSocket.CLOSED;
			this.onclose?.(ev);
		};

		this.ws.onmessage = (ev) => {
			if (this.closed) return;
			let text = '';
			if (typeof ev.data === 'string') {
				text = ev.data;
			} else if (ev.data instanceof ArrayBuffer) {
				text = new TextDecoder().decode(ev.data);
			} else {
				return;
			}
			let msg: { kind?: string; data?: string; error?: string };
			try {
				msg = JSON.parse(text) as { kind?: string; data?: string; error?: string };
			} catch {
				return;
			}

			if (msg.kind === 'ready') {
				this.clearTimer();
				if (this.opened) return;
				this.opened = true;
				this.readyState = WebSocket.OPEN;
				this.onopen?.(new Event('open'));
				return;
			}

			if (msg.kind === 'data' && typeof msg.data === 'string' && msg.data.length > 0) {
				const bytes = decodeBase64(msg.data);
				const buf =
					bytes.byteOffset === 0 && bytes.byteLength === bytes.buffer.byteLength
						? (bytes.buffer as ArrayBuffer)
						: bytes.slice().buffer;
				this.onmessage?.({ data: buf });
				return;
			}

			if (msg.kind === 'error') {
				this.fail(msg.error || 'Failed to connect to remote VNC port');
				return;
			}

			if (msg.kind === 'eof') {
				this.close(1000, 'Remote closed');
			}
		};
	}

	send(data: ArrayBuffer | ArrayBufferView | string) {
		if (this.closed || !this.opened || this.ws.readyState !== WebSocket.OPEN) return;
		let bytes: Uint8Array;
		if (typeof data === 'string') {
			bytes = new TextEncoder().encode(data);
		} else if (data instanceof ArrayBuffer) {
			bytes = new Uint8Array(data);
		} else {
			bytes = new Uint8Array(data.buffer, data.byteOffset, data.byteLength);
		}
		for (let offset = 0; offset < bytes.length; offset += PORT_FORWARD_CHUNK_SIZE) {
			const chunk = bytes.subarray(offset, Math.min(bytes.length, offset + PORT_FORWARD_CHUNK_SIZE));
			this.ws.send(JSON.stringify({ kind: 'data', data: encodeBase64(chunk) }));
		}
	}

	close(code = 1000, reason = '') {
		this.clearTimer();
		if (this.closed) return;
		this.closed = true;
		this.readyState = WebSocket.CLOSED;
		try {
			if (this.opened && this.ws.readyState === WebSocket.OPEN) {
				this.ws.send(JSON.stringify({ kind: 'eof' }));
			}
		} catch {
			// ignore
		}
		try {
			this.ws.close(code, reason);
		} catch {
			// ignore
		}
		this.onclose?.(new CloseEvent('close', { code, reason, wasClean: code === 1000 }));
	}

	private clearTimer() {
		if (this.timer) {
			clearTimeout(this.timer);
			this.timer = null;
		}
	}

	private fail(reason: string) {
		this.clearTimer();
		if (this.closed) return;
		this.closed = true;
		this.readyState = WebSocket.CLOSED;
		try {
			this.ws.close();
		} catch {
			// ignore
		}
		this.onerror?.(new ErrorEvent('error', { message: reason }));
		this.onclose?.(new CloseEvent('close', { code: 1006, reason, wasClean: false }));
	}
}

export async function openRawPortForwardSocket(
	deviceId: number,
	remoteHost: string,
	remotePort: number
): Promise<PortForwardChannel> {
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
	return new PortForwardChannel(wsUrl, webKey, remoteHost, remotePort);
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
