export function pcmRMS(pcm: Uint8Array): number {
	const samples = Math.floor(pcm.byteLength / 2);
	if (samples === 0) return 0;
	const view = new DataView(pcm.buffer, pcm.byteOffset, pcm.byteLength);
	let sum = 0;
	for (let i = 0; i < samples; i++) {
		const s = view.getInt16(i * 2, true) / 32768;
		sum += s * s;
	}
	return Math.sqrt(sum / samples);
}

export function downsampleToInt16(input: Float32Array, inRate: number, outRate: number): Uint8Array {
	if (inRate <= outRate) {
		const buf = new ArrayBuffer(input.length * 2);
		const view = new DataView(buf);
		for (let i = 0; i < input.length; i++) {
			const s = Math.max(-1, Math.min(1, input[i]));
			view.setInt16(i * 2, s < 0 ? s * 0x8000 : s * 0x7fff, true);
		}
		return new Uint8Array(buf);
	}
	const ratio = inRate / outRate;
	const outLen = Math.max(1, Math.floor(input.length / ratio));
	const buf = new ArrayBuffer(outLen * 2);
	const view = new DataView(buf);
	for (let i = 0; i < outLen; i++) {
		const start = Math.floor(i * ratio);
		const end = Math.min(input.length, Math.max(start + 1, Math.floor((i + 1) * ratio)));
		let sum = 0;
		for (let j = start; j < end; j++) sum += input[j];
		const s = Math.max(-1, Math.min(1, sum / (end - start)));
		view.setInt16(i * 2, s < 0 ? s * 0x8000 : s * 0x7fff, true);
	}
	return new Uint8Array(buf);
}

export function encodeWav(chunks: Uint8Array[], sampleRate: number, channels = 1): Blob {
	let dataLen = 0;
	for (const c of chunks) dataLen += c.byteLength;
	const out = new Uint8Array(44 + dataLen);
	const view = new DataView(out.buffer);
	const writeStr = (off: number, str: string) => {
		for (let i = 0; i < str.length; i++) out[off + i] = str.charCodeAt(i);
	};
	writeStr(0, 'RIFF');
	view.setUint32(4, 36 + dataLen, true);
	writeStr(8, 'WAVE');
	writeStr(12, 'fmt ');
	view.setUint32(16, 16, true);
	view.setUint16(20, 1, true);
	view.setUint16(22, channels, true);
	view.setUint32(24, sampleRate, true);
	view.setUint32(28, sampleRate * channels * 2, true);
	view.setUint16(32, channels * 2, true);
	view.setUint16(34, 16, true);
	writeStr(36, 'data');
	view.setUint32(40, dataLen, true);
	let pos = 44;
	for (const c of chunks) {
		out.set(c, pos);
		pos += c.byteLength;
	}
	return new Blob([out], { type: 'audio/wav' });
}

export async function listLocalMicrophones(): Promise<{ deviceId: string; label: string }[]> {
	if (!navigator.mediaDevices?.enumerateDevices) return [];
	try {
		const list = await navigator.mediaDevices.enumerateDevices();
		return list
			.filter((d) => d.kind === 'audioinput')
			.map((d, idx) => ({ deviceId: d.deviceId, label: d.label || `Microphone ${idx + 1}` }));
	} catch {
		return [];
	}
}

export interface LocalAudioCapture {
	stop: () => void;
}

export async function startLocalAudioCapture(opts: {
	mode: 'mic' | 'system';
	deviceId?: string;
	sampleRate: number;
	onChunk: (pcm: Uint8Array) => void;
	onEnded?: () => void;
}): Promise<LocalAudioCapture> {
	if (!navigator.mediaDevices) throw new Error('Audio capture requires HTTPS or localhost');
	let mediaStream: MediaStream;
	if (opts.mode === 'system') {
		const ds = await navigator.mediaDevices.getDisplayMedia({
			video: true,
			audio: { echoCancellation: false, noiseSuppression: false, autoGainControl: false }
		});
		const audioTracks = ds.getAudioTracks();
		for (const vt of ds.getVideoTracks()) vt.stop();
		if (audioTracks.length === 0) throw new Error('No audio track shared (check "Share audio" in picker)');
		mediaStream = new MediaStream(audioTracks);
	} else {
		mediaStream = await navigator.mediaDevices.getUserMedia({
			audio: {
				deviceId: opts.deviceId ? { exact: opts.deviceId } : undefined,
				echoCancellation: true,
				noiseSuppression: true,
				autoGainControl: true
			}
		});
	}

	mediaStream.getAudioTracks()[0]?.addEventListener('ended', () => opts.onEnded?.());
	const audioCtx = new AudioContext();
	if (audioCtx.state === 'suspended') await audioCtx.resume();
	const src = audioCtx.createMediaStreamSource(mediaStream);
	const procNode = audioCtx.createScriptProcessor(2048, 1, 1);
	const muteGain = audioCtx.createGain();
	muteGain.gain.value = 0;

	let stopped = false;
	procNode.onaudioprocess = (ev) => {
		if (stopped) return;
		const ch = ev.inputBuffer.getChannelData(0);
		opts.onChunk(downsampleToInt16(ch, audioCtx.sampleRate, opts.sampleRate));
	};
	src.connect(procNode);
	procNode.connect(muteGain);
	muteGain.connect(audioCtx.destination);

	return {
		stop: () => {
			if (stopped) return;
			stopped = true;
			procNode.disconnect();
			procNode.onaudioprocess = null;
			void audioCtx.close();
			for (const t of mediaStream.getTracks()) t.stop();
		}
	};
}
