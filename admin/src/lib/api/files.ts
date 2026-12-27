import { bgTasks } from '$stores/bgTasks.svelte';
import { openSession } from './session';
import { decodeBase64, encodeBase64 } from '$lib/media/frames';

export function remoteSep(path: string): string {
	return path.includes('\\') || /^[a-zA-Z]:/.test(path) ? '\\' : '/';
}

export function remoteJoin(dir: string, name: string): string {
	if (!dir) return name;
	const sep = remoteSep(dir);
	const cleanName = name.replace(/^[\\/]+/, '').replace(/[\\/]+/g, sep);
	return dir.endsWith(sep) ? dir + cleanName : dir + sep + cleanName;
}

export function mediaUploadName(filename: string): string {
	const ext = filename.match(/\.([a-z0-9]{1,12})$/i)?.[1] || 'bin';
	return 'noduno-media-' + randomTransferId() + '.' + ext;
}

function randomTransferId(): string {
	const bytes = new Uint8Array(16);
	if (typeof crypto !== 'undefined' && crypto.getRandomValues) {
		crypto.getRandomValues(bytes);
	} else {
		for (let i = 0; i < bytes.length; i++) bytes[i] = Math.floor(Math.random() * 256);
	}
	return Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('');
}

function transferTask(label: string, onStop: () => void) {
	const task = bgTasks.begin({ kind: 'task', label, onStop });
	let last = 0;
	return {
		finish: task.finish,
		progress(sent: number, total: number) {
			const now = performance.now();
			if (total <= 0 || (sent < total && now - last < 100)) return;
			last = now;
			task.update({ progress: sent / total });
		}
	};
}

export async function uploadRemoteBytes(
	deviceId: number,
	destPath: string,
	bytes: Uint8Array | Blob,
	onProgress?: (sent: number, total: number) => void,
	mediaSignal?: AbortSignal
): Promise<void> {
	const total = bytes instanceof Blob ? bytes.size : bytes.length;
	const signal = mediaSignal;
	const s = await openSession(deviceId, 'files', signal);
	const transfer = randomTransferId();
	const cancel = () => { s.send({ Op: 'cancel' }); s.close(); };
	const task = signal ? undefined : transferTask('Upload to device ' + deviceId, cancel);
	signal?.addEventListener('abort', cancel);
	try {
		signal?.throwIfAborted();
		await new Promise<void>((resolve, reject) => {
			let offset = 0;
			let finishing = false;
			let timer: ReturnType<typeof setTimeout>;
			function reset() {
				clearTimeout(timer);
				timer = setTimeout(() => { reject(new Error('Upload timed out')); cancel(); }, 45000);
			}
			s.onClose(() => { clearTimeout(timer); reject(new Error('Upload interrupted')); });
			s.onMessage(async msg => {
				try {
					clearTimeout(timer);
					if (msg.Error || msg.error) throw new Error(String(msg.Error || msg.error));
					if (msg.Done || msg.done) {
						if (!finishing) throw new Error('Upload ended early');
						return resolve();
					}
					if ((msg.Offset ?? msg.offset) !== offset || finishing) throw new Error('Invalid upload acknowledgement');
					task?.progress(offset, total);
					onProgress?.(offset, total);
					if (offset === total) {
						finishing = true;
						s.send({ Offset: offset, Done: true });
					} else {
						const end = Math.min(total, offset + 256 * 1024);
						const chunk = bytes instanceof Blob ? new Uint8Array(await bytes.slice(offset, end).arrayBuffer()) : bytes.subarray(offset, end);
						signal?.throwIfAborted();
						s.send({ Offset: offset, Data: encodeBase64(chunk) });
						offset = end;
					}
					reset();
				} catch (error) { reject(error); cancel(); }
			});
			reset();
			s.send({ Op: 'upload', Path: destPath, Transfer: transfer, Offset: 0, Total: total, media_upload: !!mediaSignal });
		});
	} finally {
		signal?.removeEventListener('abort', cancel);
		task?.finish();
		s.close();
	}
}

export async function downloadRemoteBytes(
	deviceId: number,
	op: 'download' | 'download-zip',
	paths: string[],
	onProgress?: (received: number, total: number) => void
): Promise<Uint8Array> {
	const s = await openSession(deviceId, 'files');
	const task = transferTask('Download from device ' + deviceId, () => s.close());
	try {
		return await new Promise<Uint8Array>((resolve, reject) => {
			const chunks: Uint8Array[] = [];
			let total = 0;
			let received = 0;
			let settled = false;
			const off = s.onMessage((msg) => {
				const errText = (typeof msg.error === 'string' && msg.error) || (typeof msg.Error === 'string' && msg.Error) || '';
				if (errText) {
					off();
					if (!settled) {
						settled = true;
						reject(new Error(errText));
					}
					return;
				}
				const msgTotal = typeof msg.total === 'number' ? msg.total : typeof msg.Total === 'number' ? msg.Total : 0;
				if (msgTotal > 0) total = msgTotal;
				const msgData = (typeof msg.data === 'string' && msg.data) || (typeof msg.Data === 'string' && msg.Data) || '';
				if (msgData.length > 0) {
					const bytes = decodeBase64(msgData);
					chunks.push(bytes);
					received += bytes.length;
					task.progress(received, total);
					onProgress?.(received, total);
					s.send({ op: 'ack', offset: received });
				}
				if (msg.done || msg.Done) {
					off();
					if (!settled) {
						settled = true;
						const merged = new Uint8Array(received);
						let pos = 0;
						for (const c of chunks) {
							merged.set(c, pos);
							pos += c.length;
						}
						resolve(merged);
					}
				}
			});
			s.onClose(() => {
				if (!settled) {
					settled = true;
					reject(new Error('Transfer interrupted'));
				}
			});
			s.send(op === 'download-zip' ? { op: 'download-zip', paths } : { op: 'download', path: paths[0], offset: 0 });
		});
	} finally {
		task.finish();
		s.close();
	}
}
