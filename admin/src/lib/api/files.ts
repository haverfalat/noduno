import { bgTasks } from '$stores/bgTasks.svelte';
import { openSession } from './session';
import { decodeBase64, encodeBase64 } from '$lib/media/frames';
import { formatSpeed } from '$utils/format';

export type TransferPhase = 'archiving' | 'transferring' | 'saving';

export interface TransferProgress {
	phase: TransferPhase;
	loaded: number;
	total: number;
	speedBps: number;
	etaSeconds: number;
	currentFile?: string;
}

export interface TransferOptions {
	signal?: AbortSignal;
	label?: string;
	mediaUpload?: boolean;
	trackInBg?: boolean;
}

export class TransferCancelledError extends Error {
	constructor(message = 'Transfer cancelled') {
		super(message);
		this.name = 'AbortError';
	}
}

export function isTransferCancelled(err: unknown): boolean {
	if (!err) return false;
	if (err instanceof TransferCancelledError) return true;
	if (err instanceof DOMException && err.name === 'AbortError') return true;
	if (err instanceof Error && (err.name === 'AbortError' || /cancel/i.test(err.message))) return true;
	return false;
}

export function remoteSep(path: string): string {
	return path.includes('\\') || /^[a-zA-Z]:/.test(path) ? '\\' : '/';
}

export function remoteJoin(dir: string, name: string): string {
	if (!dir) return name;
	const sep = remoteSep(dir);
	const cleanName = name.replace(/^[\\/]+/, '').replace(/[\\/]+/g, sep);
	return dir.endsWith(sep) ? dir + cleanName : dir + sep + cleanName;
}

export function remoteBaseName(path: string): string {
	const trimmed = path.replace(/[\\/]+$/, '');
	const idx = Math.max(trimmed.lastIndexOf('/'), trimmed.lastIndexOf('\\'));
	return idx >= 0 ? trimmed.slice(idx + 1) : trimmed;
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

export class SpeedMeter {
	private startedAt = performance.now();
	private lastAt = this.startedAt;
	private lastBytes = 0;
	private emaBps = 0;

	reset() {
		this.startedAt = performance.now();
		this.lastAt = this.startedAt;
		this.lastBytes = 0;
		this.emaBps = 0;
	}

	sample(loaded: number, total: number): { speedBps: number; etaSeconds: number } {
		const now = performance.now();
		const dt = (now - this.lastAt) / 1000;
		const dBytes = loaded - this.lastBytes;
		if (dt >= 0.15 && dBytes >= 0) {
			const inst = dBytes / dt;
			this.emaBps = this.emaBps > 0 ? this.emaBps * 0.65 + inst * 0.35 : inst;
			this.lastAt = now;
			this.lastBytes = loaded;
		} else if (this.emaBps === 0 && loaded > 0) {
			const elapsed = Math.max(0.05, (now - this.startedAt) / 1000);
			this.emaBps = loaded / elapsed;
		}
		const speedBps = this.emaBps;
		const remaining = total > loaded ? total - loaded : 0;
		const etaSeconds = speedBps > 0 && total > 0 ? remaining / speedBps : -1;
		return { speedBps, etaSeconds };
	}

	average(loaded: number): { elapsedSec: number; avgBps: number } {
		const elapsedSec = Math.max(0.01, (performance.now() - this.startedAt) / 1000);
		return { elapsedSec, avgBps: loaded / elapsedSec };
	}
}

function transferTask(baseLabel: string, onStop: () => void) {
	const task = bgTasks.begin({ kind: 'task', label: baseLabel, onStop });
	let last = 0;
	return {
		finish: task.finish,
		progress(info: TransferProgress) {
			const now = performance.now();
			const finished = info.total > 0 && info.loaded >= info.total;
			if (!finished && now - last < 150) return;
			last = now;
			const pct = info.total > 0 ? Math.min(1, info.loaded / info.total) : undefined;
			const speed = info.speedBps > 0 ? ` (${formatSpeed(info.speedBps)})` : '';
			const prefix = info.phase === 'archiving' ? 'Archiving ' : '';
			task.update({
				label: `${prefix}${baseLabel}${speed}`,
				progress: pct
			});
		}
	};
}

const UPLOAD_CHUNK_BYTES = 512 * 1024;

export async function uploadRemoteBytes(
	deviceId: number,
	destPath: string,
	bytes: Uint8Array | Blob,
	onProgress?: (sent: number, total: number, info?: TransferProgress) => void,
	optionsOrMediaSignal?: AbortSignal | TransferOptions
): Promise<void> {
	const opts: TransferOptions =
		optionsOrMediaSignal instanceof AbortSignal
			? { signal: optionsOrMediaSignal, mediaUpload: true, trackInBg: false }
			: optionsOrMediaSignal ?? {};
	const signal = opts.signal;
	const mediaUpload = !!opts.mediaUpload;
	const trackInBg = opts.trackInBg ?? !mediaUpload;

	if (signal?.aborted) throw new TransferCancelledError();

	const total = bytes instanceof Blob ? bytes.size : bytes.length;
	const s = await openSession(deviceId, 'files', signal);
	const transfer = randomTransferId();
	const meter = new SpeedMeter();
	let cancelled = false;

	const cancel = () => {
		if (cancelled) return;
		cancelled = true;
		try {
			s.send({ Op: 'cancel' });
		} catch {
			// ignore
		}
		s.close();
	};

	const label = opts.label || `Upload ${remoteBaseName(destPath) || `to device ${deviceId}`}`;
	const task = trackInBg ? transferTask(label, cancel) : undefined;
	signal?.addEventListener('abort', cancel, { once: true });

	try {
		if (signal?.aborted) throw new TransferCancelledError();
		await new Promise<void>((resolve, reject) => {
			let offset = 0;
			let finishing = false;
			let settled = false;
			let timer: ReturnType<typeof setTimeout>;
			const finish = (err?: unknown) => {
				if (settled) return;
				settled = true;
				clearTimeout(timer);
				if (err) reject(err);
				else resolve();
			};
			function reset() {
				clearTimeout(timer);
				timer = setTimeout(() => {
					cancel();
					finish(new Error('Upload timed out'));
				}, 45000);
			}
			s.onClose(() => {
				if (cancelled || signal?.aborted) finish(new TransferCancelledError());
				else finish(new Error('Upload interrupted'));
			});
			s.onMessage(async (msg) => {
				if (settled) return;
				try {
					clearTimeout(timer);
					if (cancelled || signal?.aborted) {
						finish(new TransferCancelledError());
						return;
					}
					if (msg.Error || msg.error) throw new Error(String(msg.Error || msg.error));
					if (msg.Done || msg.done) {
						if (!finishing) throw new Error('Upload ended early');
						const { speedBps } = meter.sample(total, total);
						const info: TransferProgress = {
							phase: 'transferring',
							loaded: total,
							total,
							speedBps,
							etaSeconds: 0
						};
						task?.progress(info);
						onProgress?.(total, total, info);
						return finish();
					}
					if ((msg.Offset ?? msg.offset) !== offset || finishing) {
						throw new Error('Invalid upload acknowledgement');
					}
					const { speedBps, etaSeconds } = meter.sample(offset, total);
					const info: TransferProgress = {
						phase: 'transferring',
						loaded: offset,
						total,
						speedBps,
						etaSeconds
					};
					task?.progress(info);
					onProgress?.(offset, total, info);

					if (offset === total) {
						finishing = true;
						s.send({ Offset: offset, Done: true });
					} else {
						const end = Math.min(total, offset + UPLOAD_CHUNK_BYTES);
						const chunk =
							bytes instanceof Blob
								? new Uint8Array(await bytes.slice(offset, end).arrayBuffer())
								: bytes.subarray(offset, end);
						if (cancelled || signal?.aborted) {
							finish(new TransferCancelledError());
							return;
						}
						s.send({ Offset: offset, Data: encodeBase64(chunk) });
						offset = end;
					}
					reset();
				} catch (error) {
					cancel();
					finish(cancelled || signal?.aborted ? new TransferCancelledError() : error);
				}
			});
			reset();
			s.send({
				Op: 'upload',
				Path: destPath,
				Transfer: transfer,
				Offset: 0,
				Total: total,
				media_upload: mediaUpload
			});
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
	onProgress?: (received: number, total: number, info?: TransferProgress) => void,
	options?: TransferOptions
): Promise<Uint8Array> {
	const signal = options?.signal;
	const trackInBg = options?.trackInBg ?? true;
	if (signal?.aborted) throw new TransferCancelledError();

	const s = await openSession(deviceId, 'files', signal);
	const meter = new SpeedMeter();
	let cancelled = false;

	const cancel = () => {
		if (cancelled) return;
		cancelled = true;
		try {
			s.send({ Op: 'cancel' });
		} catch {
			// ignore
		}
		s.close();
	};

	const fallbackName = paths.length === 1 ? remoteBaseName(paths[0]) : `${paths.length} items`;
	const label = options?.label || `Download ${fallbackName || `from device ${deviceId}`}`;
	const task = trackInBg ? transferTask(label, cancel) : undefined;
	signal?.addEventListener('abort', cancel, { once: true });

	try {
		if (signal?.aborted) throw new TransferCancelledError();
		return await new Promise<Uint8Array>((resolve, reject) => {
			const chunks: Uint8Array[] = [];
			let total = 0;
			let received = 0;
			let settled = false;
			let currentPhase: TransferPhase = op === 'download-zip' ? 'archiving' : 'transferring';
			let timer: ReturnType<typeof setTimeout>;

			const finish = (result?: Uint8Array, err?: unknown) => {
				if (settled) return;
				settled = true;
				clearTimeout(timer);
				if (err) reject(err);
				else resolve(result!);
			};

			const reset = () => {
				clearTimeout(timer);
				timer = setTimeout(() => {
					cancel();
					finish(undefined, new Error('Download timed out'));
				}, 45000);
			};

			const off = s.onMessage((msg) => {
				if (settled) return;
				reset();
				if (cancelled || signal?.aborted) {
					off();
					finish(undefined, new TransferCancelledError());
					return;
				}
				const errText =
					(typeof msg.error === 'string' && msg.error) ||
					(typeof msg.Error === 'string' && msg.Error) ||
					'';
				if (errText) {
					off();
					finish(undefined, new Error(errText));
					return;
				}

				const msgOp =
					(typeof msg.op === 'string' && msg.op) ||
					(typeof msg.Op === 'string' && msg.Op) ||
					'';
				if (msgOp === 'progress') {
					const packed =
						typeof msg.offset === 'number'
							? msg.offset
							: typeof msg.Offset === 'number'
								? msg.Offset
								: 0;
					const archTotal =
						typeof msg.total === 'number'
							? msg.total
							: typeof msg.Total === 'number'
								? msg.Total
								: 0;
					const currentFile =
						(typeof msg.path === 'string' && msg.path) ||
						(typeof msg.Path === 'string' && msg.Path) ||
						'';
					const { speedBps, etaSeconds } = meter.sample(packed, archTotal);
					const info: TransferProgress = {
						phase: 'archiving',
						loaded: packed,
						total: archTotal,
						speedBps,
						etaSeconds,
						currentFile: currentFile || undefined
					};
					task?.progress(info);
					onProgress?.(packed, archTotal, info);
					return;
				}

				const msgTotal =
					typeof msg.total === 'number'
						? msg.total
						: typeof msg.Total === 'number'
							? msg.Total
							: 0;
				if (msgTotal > 0) total = msgTotal;

				const msgData =
					(typeof msg.data === 'string' && msg.data) ||
					(typeof msg.Data === 'string' && msg.Data) ||
					'';
				if (msgData.length > 0) {
					if (currentPhase !== 'transferring') {
						currentPhase = 'transferring';
						meter.reset();
					}
					const bytes = decodeBase64(msgData);
					chunks.push(bytes);
					received += bytes.length;
					const { speedBps, etaSeconds } = meter.sample(received, total);
					const info: TransferProgress = {
						phase: 'transferring',
						loaded: received,
						total,
						speedBps,
						etaSeconds
					};
					task?.progress(info);
					onProgress?.(received, total, info);
					s.send({ op: 'ack', offset: received });
				}

				if (msg.done || msg.Done) {
					off();
					const merged = new Uint8Array(received);
					let pos = 0;
					for (const c of chunks) {
						merged.set(c, pos);
						pos += c.length;
					}
					finish(merged);
				}
			});

			s.onClose(() => {
				if (cancelled || signal?.aborted) finish(undefined, new TransferCancelledError());
				else finish(undefined, new Error('Transfer interrupted'));
			});

			reset();
			s.send(
				op === 'download-zip'
					? { op: 'download-zip', paths }
					: { op: 'download', path: paths[0], offset: 0 }
			);
		});
	} finally {
		signal?.removeEventListener('abort', cancel);
		task?.finish();
		s.close();
	}
}
