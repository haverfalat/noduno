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
	if (typeof MediaRecorder === 'undefined' || !canvas.captureStream) return null;
	const stream = canvas.captureStream(Math.max(5, Math.min(fps || 10, 15)));
	const mime =
		['video/mp4;codecs=avc1', 'video/mp4', 'video/webm;codecs=vp9', 'video/webm;codecs=vp8', 'video/webm'].find((m) =>
			MediaRecorder.isTypeSupported(m)
		) ?? '';
	const rec = new MediaRecorder(stream, mime ? { mimeType: mime } : undefined);
	const chunks: Blob[] = [];
	rec.ondataavailable = (e) => {
		if (e.data.size > 0) chunks.push(e.data);
	};
	rec.onstop = () => {
		for (const t of stream.getTracks()) t.stop();
		if (chunks.length === 0) {
			finished(null, 'No video frames recorded');
			return;
		}
		const outMime = rec.mimeType || mime || 'video/webm';
		const ext = outMime.includes('webm') ? 'webm' : 'mp4';
		finished({ blob: new Blob(chunks, { type: outMime }), name: `${prefix}-${Date.now()}.${ext}` });
	};
	rec.start(1000);
	return {
		stop: () => {
			if (rec.state !== 'inactive') rec.stop();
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

	const { width, height } = fitEvenDimensions(canvas.width, canvas.height);
	const targetFps = Math.max(5, Math.min(Math.round(fps || 15), 24));
	const scratch = document.createElement('canvas');
	scratch.width = width;
	scratch.height = height;
	const sctx = scratch.getContext('2d');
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
	let lastTsUs = -1;
	const startUs = performance.now() * 1000;
	let fallbackRec: { stop: () => void } | null = null;
	let timer: ReturnType<typeof setInterval> | null = null;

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
			// If WebCodecs fails before producing any chunks, switch to MediaRecorder seamlessly.
			if (!stopped && chunksWritten === 0 && !fallbackRec) {
				if (timer) {
					clearInterval(timer);
					timer = null;
				}
				fallbackRec = createMediaRecorderFallback(canvas, targetFps, prefix, finished);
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
				bitrate: 2_500_000,
				framerate: targetFps,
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

	const grab = () => {
		if (stopped || failed || encoder.state !== 'configured') return;
		if (encoder.encodeQueueSize > 4) return;
		try {
			sctx.drawImage(canvas, 0, 0, width, height);
			let ts = Math.max(frameIdx * Math.round(1_000_000 / targetFps), Math.round(performance.now() * 1000 - startUs));
			if (ts <= lastTsUs) ts = lastTsUs + 1000;
			lastTsUs = ts;
			const vf = new VideoFrame(scratch, { timestamp: ts });
			encoder.encode(vf, { keyFrame: frameIdx % (targetFps * 2) === 0 });
			vf.close();
			frameIdx++;
		} catch {
			// skip dropped frame
		}
	};

	grab();
	timer = setInterval(grab, Math.round(1000 / targetFps));

	return {
		stop: () => {
			if (stopped) return;
			stopped = true;
			if (timer) {
				clearInterval(timer);
				timer = null;
			}
			if (fallbackRec) {
				fallbackRec.stop();
				return;
			}
			void (async () => {
				try {
					if (!failed && encoder.state === 'configured') {
						await encoder.flush();
					}
					if (encoder.state !== 'closed') encoder.close();
					if (failed || chunksWritten === 0) {
						finished(null, failReason ? `MP4 encoder failed: ${failReason}` : 'No video frames recorded');
						return;
					}
					muxer.finalize();
					finished({
						blob: new Blob([target.buffer], { type: 'video/mp4' }),
						name: `${prefix}-${Date.now()}.mp4`
					});
				} catch (err) {
					const detail = err instanceof Error ? err.message : String(err);
					finished(null, `Failed to finalize MP4 recording${detail ? `: ${detail}` : ''}`);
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

	const mp4 = createMp4Recorder(canvas, fps, prefix, finished);
	if (mp4) return mp4;

	return createMediaRecorderFallback(canvas, fps, prefix, finished);
}
