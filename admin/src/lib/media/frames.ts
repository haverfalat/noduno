export const TILE_SIDE = 64;
export const TILE_COLUMNS = 16;
export const TILE_MARKER = 65535;

export interface ParsedMediaFrame {
	format: 'jpeg' | 'png' | 'h264';
	width: number;
	height: number;
	seq: number;
	patch: boolean;
	x: number;
	y: number;
	captureUs: number;
	encodeUs: number;
	dropped: number;
	data: Uint8Array;
}

export interface ParsedAudioFrame {
	sampleRate: number;
	channels: number;
	seq: number;
	timestamp: number;
	level: number;
	data: Uint8Array;
}

export function parseMediaFrame(buf: ArrayBuffer): ParsedMediaFrame | null {
	if (buf.byteLength <= 13) return null;
	const view = new DataView(buf);
	const tag = view.getUint8(0);
	const fmtCode = tag & 63;
	if (fmtCode !== 1 && fmtCode !== 2 && fmtCode !== 4) return null;
	const format: 'jpeg' | 'png' | 'h264' = fmtCode === 2 ? 'png' : fmtCode === 4 ? 'h264' : 'jpeg';
	const width = view.getUint16(1, false);
	const height = view.getUint16(3, false);
	const seq = Number(view.getBigUint64(5, false));
	if ((tag & 128) !== 0) {
		if (buf.byteLength <= 37) return null;
		return {
			format,
			width,
			height,
			seq,
			patch: (tag & 64) !== 0,
			x: view.getUint16(33, false),
			y: view.getUint16(35, false),
			captureUs: view.getUint32(21, false),
			encodeUs: view.getUint32(25, false),
			dropped: view.getUint32(29, false),
			data: new Uint8Array(buf, 37)
		};
	}
	return {
		format,
		width,
		height,
		seq,
		patch: false,
		x: 0,
		y: 0,
		captureUs: 0,
		encodeUs: 0,
		dropped: 0,
		data: new Uint8Array(buf, 13)
	};
}

export function encodeMediaFrame(jpeg: Uint8Array, width: number, height: number, seq: number): Uint8Array {
	const out = new Uint8Array(13 + jpeg.byteLength);
	const view = new DataView(out.buffer);
	view.setUint8(0, 1);
	view.setUint16(1, Math.min(65535, Math.max(1, width)), false);
	view.setUint16(3, Math.min(65535, Math.max(1, height)), false);
	view.setBigUint64(5, BigInt(seq), false);
	out.set(jpeg, 13);
	return out;
}

export function parseAudioFrame(buf: ArrayBuffer): ParsedAudioFrame | null {
	if (buf.byteLength <= 25) return null;
	const view = new DataView(buf);
	if (view.getUint8(0) !== 3) return null;
	return {
		sampleRate: view.getUint32(1, false),
		channels: view.getUint8(5) || 1,
		seq: view.getUint32(6, false),
		timestamp: Number(view.getBigUint64(10, false)),
		level: view.getFloat32(18, false),
		data: new Uint8Array(buf, 25)
	};
}

export function decodeBase64(b64: string): Uint8Array {
	const bin = atob(b64);
	const out = new Uint8Array(bin.length);
	for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
	return out;
}

export function encodeBase64(bytes: Uint8Array): string {
	let bin = '';
	const chunk = 0x8000;
	for (let i = 0; i < bytes.length; i += chunk) {
		bin += String.fromCharCode(...bytes.subarray(i, i + chunk));
	}
	return btoa(bin);
}

export function downloadBlob(blob: Blob, filename: string) {
	const url = URL.createObjectURL(blob);
	const a = document.createElement('a');
	a.href = url;
	a.download = filename;
	document.body.appendChild(a);
	a.click();
	a.remove();
	setTimeout(() => URL.revokeObjectURL(url), 60000);
}
