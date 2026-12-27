import { Muxer, ArrayBufferTarget } from 'mp4-muxer';

export interface Capture {
	blob: Blob;
	name: string;
}

function fitEvenDimensions(w: number, h: number): { width: number; height: number } {
	let width = Math.max(2, w);
	let height = Math.max(2, h);
	const maxW = 1920;
	const maxH = 1080;
	if (width > maxW || height > maxH) {
		const ratio = Math.min(maxW / width, maxH / height);
		width = Math.round(width * ratio);
		height = Math.round(height * ratio);
	}
	width = Math.max(2, width & ~1);
	height = Math.max(2, height & ~1);
	return { width, height };
}

function pickH264Codecs(width: number, height: number): string[] {
	const pixels = width * height;
	if (pixels <= 1280 * 720) {
		return ['avc1.42001f', 'avc1.4d001f', 'avc1.64001f', 'avc1.420028'];
	}
	if (pixels <= 1920 * 1088) {
		return ['avc1.420028', 'avc1.4d0028', 'avc1.640028', 'avc1.42002a'];
	}
	return ['avc1.420033', 'avc1.640033', 'avc1.4d0033'];
}

function createMediaRecorderFallback(
	canvas: HTMLCanvasElement,
	fps: number,
	prefix: string,
	finished: (capture: Capture | null, error?: string) => void
): { stop: () => void } | null {
	if (typeof MediaRecorder === 'undefined' || typeof canvas.captureStream !== 'function') return null;
	let done = false;
	const finishOnce = (capture: Capture | null, error?: string) => {
		if (done) return;
		done = true;
		finished(capture, error);
	};

	const targetFps = Math.max(15, Math.min(Math.round(fps || 30), 30));
	const stream = canvas.captureStream(targetFps);
	const mime =
		['video/mp4;codecs=avc1', 'video/mp4', 'video/webm;codecs=vp9', 'video/webm;codecs=vp8', 'video/webm'].find((m) =>
			MediaRecorder.isTypeSupported(m)
		) ?? '';
	const opts: MediaRecorderOptions = { videoBitsPerSecond: 6_000_000 };
	if (mime) opts.mimeType = mime;
	const rec = new MediaRecorder(stream, opts);
	const chunks: Blob[] = [];
	rec.ondataavailable = (e) => {
		if (e.data.size > 0) chunks.push(e.data);
	};
	rec.onerror = () => {
		for (const t of stream.getTracks()) t.stop();
		finishOnce(null, 'MediaRecorder failed');
	};
	rec.onstop = () => {
		for (const t of stream.getTracks()) t.stop();
		if (chunks.length === 0) {
			finishOnce(null, 'No video frames recorded');
			return;
		}
		const outMime = rec.mimeType || mime || 'video/webm';
		const ext = outMime.includes('webm') ? 'webm' : 'mp4';
		finishOnce({ blob: new Blob(chunks, { type: outMime }), name: `${prefix}-${Date.now()}.${ext}` });
	};
	// Start without short timeslices to avoid fragmented-MP4 stutter in players.
	rec.start();
	return {
		stop: () => {
			const guard = setTimeout(() => {
				for (const t of stream.getTracks()) t.stop();
				if (chunks.length > 0) {
					const outMime = rec.mimeType || mime || 'video/webm';
					const ext = outMime.includes('webm') ? 'webm' : 'mp4';
					finishOnce({ blob: new Blob(chunks, { type: outMime }), name: `${prefix}-${Date.now()}.${ext}` });
				} else {
					finishOnce(null, 'Recording timed out while finalizing');
				}
			}, 3000);
			const origStop = rec.onstop;
			rec.onstop = (ev) => {
				clearTimeout(guard);
				origStop?.call(rec, ev);
			};
			try {
				if (rec.state !== 'inactive') {
					rec.requestData();
					rec.stop();
				} else {
					clearTimeout(guard);
					finishOnce(null, 'Recorder already stopped');
				}
			} catch {
				clearTimeout(guard);
				finishOnce(null, 'Failed to stop recorder');
			}
		}
	};
}

function createMp4Recorder(
	canvas: HTMLCanvasElement,
	fps: number,
	prefix: string,
	finished: (capture: Capture | null, error?: string) => void
): { stop: () => void } | null {
	if (typeof VideoEncoder === 'undefined' || typeof VideoFrame === 'undefined') return null;

	let done = false;
	const finishOnce = (capture: Capture | null, error?: string) => {
		if (done) return;
		done = true;
		finished(capture, error);
	};

	const { width, height } = fitEvenDimensions(canvas.width, canvas.height);
	const targetFps = Math.max(15, Math.min(Math.round(fps || 30), 30));
	const frameDurMs = 1000 / targetFps;
	const frameDurUs = Math.round(1_000_000 / targetFps);
	const scratch = document.createElement('canvas');
	scratch.width = width;
	scratch.height = height;
	const sctx = scratch.getContext('2d', { alpha: false });
	if (!sctx) return null;

	const target = new ArrayBufferTarget();
	const muxer = new Muxer({
		target,
		video: { codec: 'avc', width, height },
		fastStart: 'in-memory',
		firstTimestampBehavior: 'offset'
	});

	let failed = false;
	let failReason = '';
	let stopped = false;
	let frameIdx = 0;
	let chunksWritten = 0;
	let startMs = 0;
	let lastGrabMs = 0;
	let lastTsUs = -1;
	let rafId = 0;
	let fallbackRec: { stop: () => void } | null = null;

	const encoder = new VideoEncoder({
		output: (chunk, meta) => {
			try {
				muxer.addVideoChunk(chunk, meta);
				chunksWritten++;
			} catch (err) {
				failed = true;
				failReason = err instanceof Error ? err.message : String(err);
			}
		},
		error: (err) => {
			failed = true;
			failReason = err instanceof Error ? err.message : String(err);
			if (!stopped && chunksWritten === 0 && !fallbackRec) {
				if (rafId) {
					cancelAnimationFrame(rafId);
					rafId = 0;
				}
				fallbackRec = createMediaRecorderFallback(canvas, targetFps, prefix, finishOnce);
			}
		}
	});

	const codecs = pickH264Codecs(width, height);
	let configured = false;
	for (const codec of codecs) {
		try {
			encoder.configure({
				codec,
				width,
				height,
				bitrate: 6_000_000,
				framerate: targetFps,
				latencyMode: 'realtime',
				hardwareAcceleration: 'no-preference',
				avc: { format: 'avc' }
			});
			configured = true;
			break;
		} catch {
			// try next profile/level
		}
	}
	if (!configured) {
		try {
			encoder.close();
		} catch {
			// ignore
		}
		return null;
	}

	const grab = (nowMs: number) => {
		if (stopped || failed) return;
		rafId = requestAnimationFrame(grab);
		if (encoder.state !== 'configured') return;
		if (lastGrabMs > 0 && nowMs - lastGrabMs < frameDurMs * 0.85) return;
		if (encoder.encodeQueueSize > 6) return;
		if (startMs === 0) startMs = nowMs;
		lastGrabMs = nowMs;
		try {
			sctx.drawImage(canvas, 0, 0, width, height);
			let ts = Math.round((nowMs - startMs) * 1000);
			if (ts <= lastTsUs) ts = lastTsUs + frameDurUs;
			lastTsUs = ts;
			const vf = new VideoFrame(scratch, { timestamp: ts, duration: frameDurUs });
			encoder.encode(vf, { keyFrame: frameIdx % (targetFps * 2) === 0 });
			vf.close();
			frameIdx++;
		} catch {
			// skip dropped frame
		}
	};

	rafId = requestAnimationFrame(grab);

	return {
		stop: () => {
			if (stopped) return;
			stopped = true;
			if (rafId) {
				cancelAnimationFrame(rafId);
				rafId = 0;
			}
			if (fallbackRec) {
				fallbackRec.stop();
				return;
			}
			void (async () => {
				try {
					if (!failed && encoder.state === 'configured') {
						await Promise.race([
							encoder.flush(),
							new Promise<void>((resolve) => setTimeout(resolve, 2500))
						]);
					}
				} catch {
					// proceed to finalize any chunks already encoded
				}
				try {
					if (encoder.state !== 'closed') encoder.close();
				} catch {
					// ignore
				}
				if (chunksWritten === 0) {
					finishOnce(null, failReason ? `MP4 encoder failed: ${failReason}` : 'No video frames recorded');
					return;
				}
				try {
					muxer.finalize();
					finishOnce({
						blob: new Blob([target.buffer], { type: 'video/mp4' }),
						name: `${prefix}-${Date.now()}.mp4`
					});
				} catch (err) {
					const detail = err instanceof Error ? err.message : String(err);
					finishOnce(null, `Failed to finalize MP4 recording${detail ? `: ${detail}` : ''}`);
				}
			})();
		}
	};
}

export function createCanvasRecorder(
	canvas: HTMLCanvasElement,
	fps: number,
	prefix: string,
	finished: (capture: Capture | null, error?: string) => void
): { stop: () => void } | null {
	if (!canvas || canvas.width === 0 || canvas.height === 0) return null;

	// Prefer WebCodecs + mp4-muxer (clean non-fragmented MP4 with exact frame durations & rAF pacing),
	// falling back to continuous MediaRecorder when WebCodecs isn't available.
	const mp4 = createMp4Recorder(canvas, fps, prefix, finished);
	if (mp4) return mp4;

	return createMediaRecorderFallback(canvas, fps, prefix, finished);
}
