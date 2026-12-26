import { openSession } from './session';
import { decodeBase64, encodeBase64 } from '$lib/media/frames';

export function remoteSep(path: string): string {
	return path.includes('\\') || /^[a-zA-Z]:/.test(path) ? '\\' : '/';
}

export function remoteJoin(dir: string, name: string): string {
	if (!dir) return name;
	const sep = remoteSep(dir);
	return dir.endsWith(sep) ? dir + name : dir + sep + name;
}

export function remoteMediaStagingPath(os: string, filename: string): string {
	const safeName = filename.replace(/[^a-zA-Z0-9._-]/g, '_');
	if (os === 'windows') return `C:\\Users\\Public\\noduno-media-${safeName}`;
	if (os === 'android') return `/sdcard/Download/noduno-media-${safeName}`;
	return `/tmp/noduno-media-${safeName}`;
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
			let offset = 0;
			const sendNext = () => {
				if (offset >= bytes.length) {
					s.send({ Op: 'upload', Path: destPath, Offset: offset, Total: bytes.length, Done: true });
					return;
				}
				const slice = bytes.subarray(offset, Math.min(bytes.length, offset + chunkSize));
				s.send({ Op: 'upload', Path: destPath, Offset: offset, Total: bytes.length, Data: encodeBase64(slice) });
				offset += slice.length;
				onProgress?.(offset, bytes.length);
			};
			const off = s.onMessage((msg) => {
				if (typeof msg.Error === 'string' && msg.Error) {
					off();
					reject(new Error(msg.Error));
				} else if (msg.Done) {
					off();
					resolve();
				} else if (msg.Op === 'ack') {
					sendNext();
				}
			});
			s.onClose(() => reject(new Error('Upload interrupted')));
			sendNext();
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
			const off = s.onMessage((msg) => {
				if (typeof msg.Error === 'string' && msg.Error) {
					off();
					reject(new Error(msg.Error));
					return;
				}
				if (typeof msg.Total === 'number') total = msg.Total;
				if (typeof msg.Data === 'string' && msg.Data.length > 0) {
					const bytes = decodeBase64(msg.Data);
					chunks.push(bytes);
					received += bytes.length;
					onProgress?.(received, total);
					s.send({ Op: 'ack', Offset: received });
				}
				if (msg.Done) {
					off();
					const merged = new Uint8Array(received);
					let pos = 0;
					for (const c of chunks) {
						merged.set(c, pos);
						pos += c.length;
					}
					resolve(merged);
				}
			});
			s.onClose(() => reject(new Error('Transfer interrupted')));
			s.send(op === 'download-zip' ? { Op: 'download-zip', Paths: paths } : { Op: 'download', Path: paths[0], Offset: 0 });
		});
	} finally {
		s.close();
	}
}
