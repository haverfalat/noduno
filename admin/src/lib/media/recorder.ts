import { Muxer, ArrayBufferTarget } from 'mp4-muxer';

export interface Capture {
	blob: Blob;
	name: string;
}

function createMp4Recorder(
	canvas: HTMLCanvasElement,
	fps: number,
	prefix: string,
	finished: (capture: Capture | null, error?: string) => void
): { stop: () => void } | null {
	if (typeof VideoEncoder === 'undefined' || typeof VideoFrame === 'undefined') return null;

	const width = Math.max(2, canvas.width & ~1);
	const height = Math.max(2, canvas.height & ~1);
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
		fastStart: 'in-memory'
	});

	let failed = false;
	let stopped = false;
	let frameIdx = 0;
	const startUs = performance.now() * 1000;

	const encoder = new VideoEncoder({
		output: (chunk, meta) => muxer.addVideoChunk(chunk, meta),
		error: () => {
			failed = true;
		}
	});

	try {
		encoder.configure({
			codec: 'avc1.42001f',
			width,
			height,
			bitrate: 2_000_000,
			framerate: targetFps
		});
	} catch {
		return null;
	}

	const grab = () => {
		if (stopped || failed || encoder.state !== 'configured') return;
		if (encoder.encodeQueueSize > 4) return;
		try {
			sctx.drawImage(canvas, 0, 0, width, height);
			const ts = Math.max(frameIdx * Math.round(1_000_000 / targetFps), Math.round(performance.now() * 1000 - startUs));
			const vf = new VideoFrame(scratch, { timestamp: ts });
			encoder.encode(vf, { keyFrame: frameIdx % (targetFps * 2) === 0 });
			vf.close();
			frameIdx++;
		} catch {
			// skip dropped frame
		}
	};

	grab();
	const timer = setInterval(grab, Math.round(1000 / targetFps));

	return {
		stop: () => {
			if (stopped) return;
			stopped = true;
			clearInterval(timer);
			void (async () => {
				try {
					if (!failed && encoder.state === 'configured') {
						await encoder.flush();
					}
					if (encoder.state !== 'closed') encoder.close();
					if (failed || frameIdx === 0) {
						finished(null, failed ? 'MP4 encoder failed' : 'No video frames recorded');
						return;
					}
					muxer.finalize();
					finished({
						blob: new Blob([target.buffer], { type: 'video/mp4' }),
						name: `${prefix}-${Date.now()}.mp4`
					});
				} catch {
					finished(null, 'Failed to finalize MP4 recording');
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

	if (typeof MediaRecorder === 'undefined' || !canvas.captureStream) return null;
	const stream = canvas.captureStream(Math.max(5, Math.min(fps || 10, 15)));
	const mime = ['video/mp4', 'video/webm;codecs=vp8', 'video/webm'].find((m) => MediaRecorder.isTypeSupported(m)) ?? '';
	const rec = new MediaRecorder(stream, mime ? { mimeType: mime } : undefined);
	const chunks: Blob[] = [];
	rec.ondataavailable = (e) => { if (e.data.size > 0) chunks.push(e.data); };
	rec.onstop = () => {
		for (const t of stream.getTracks()) t.stop();
		if (chunks.length === 0) { finished(null, 'No video frames recorded'); return; }
		const outMime = rec.mimeType || mime || 'video/mp4';
		const ext = outMime.includes('webm') ? 'webm' : 'mp4';
		finished({ blob: new Blob(chunks, { type: outMime }), name: `${prefix}-${Date.now()}.${ext}` });
	};
	rec.start(1000);
	return { stop: () => { if (rec.state !== 'inactive') rec.stop(); } };
}
