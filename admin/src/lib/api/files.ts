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

export function remoteMediaStagingPath(os: string, filename: string): string {
	const safeName = filename.replace(/[^a-zA-Z0-9._-]/g, '_');
	if (os === 'windows') return `C:\\Users\\Public\\noduno-media-${safeName}`;
	if (os === 'android') return `/sdcard/Download/noduno-media-${safeName}`;
	return `/tmp/noduno-media-${safeName}`;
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

export async function uploadRemoteBytes(
	deviceId: number,
	destPath: string,
	bytes: Uint8Array,
	onProgress?: (sent: number, total: number) => void
): Promise<void> {
	const s = await openSession(deviceId, 'files');
	try {
		await new Promise<void>((resolve, reject) => {
			const chunkSize = 64 * 1024;
			const transfer = randomTransferId();
			let offset = 0;
			let finished = false;
			let settled = false;

			const doneResolve = () => {
				if (settled) return;
				settled = true;
				resolve();
			};
			const doneReject = (err: Error) => {
				if (settled) return;
				settled = true;
				reject(err);
			};

			const sendNext = () => {
				if (offset >= bytes.length) {
					if (!finished) {
						finished = true;
						s.send({ op: 'upload', path: destPath, transfer, offset, total: bytes.length, done: true });
					}
					return;
				}
				const slice = bytes.subarray(offset, Math.min(bytes.length, offset + chunkSize));
				const chunkOffset = offset;
				offset += slice.length;
				s.send({
					op: 'upload',
					path: destPath,
					transfer,
					offset: chunkOffset,
					total: bytes.length,
					data: encodeBase64(slice)
				});
				onProgress?.(offset, bytes.length);
			};

			const off = s.onMessage((msg) => {
				const errText = (typeof msg.error === 'string' && msg.error) || (typeof msg.Error === 'string' && msg.Error) || '';
				if (errText) {
					off();
					doneReject(new Error(errText));
					return;
				}
				if (msg.done || msg.Done) {
					off();
					doneResolve();
					return;
				}
				const ackOffset = typeof msg.offset === 'number' ? msg.offset : typeof msg.Offset === 'number' ? msg.Offset : -1;
				if (ackOffset >= 0 || msg.op === 'ack' || msg.Op === 'ack') {
					if (ackOffset >= 0) offset = ackOffset;
					sendNext();
				}
			});
			s.onClose(() => doneReject(new Error('Upload interrupted')));

			// Handshake: declare transfer ID, destination path, offset 0, and total byte size.
			s.send({ op: 'upload', path: destPath, transfer, offset: 0, total: bytes.length });
		});
	} finally {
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
		s.close();
	}
}
