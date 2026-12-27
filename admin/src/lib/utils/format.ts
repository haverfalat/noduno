export function formatBytes(bytes: number): string {
	if (!bytes || bytes < 0) return '0 B';
	const units = ['B', 'KB', 'MB', 'GB', 'TB'];
	let v = bytes;
	let i = 0;
	while (v >= 1024 && i < units.length - 1) {
		v /= 1024;
		i++;
	}
	return `${v >= 10 || i === 0 ? v.toFixed(0) : v.toFixed(1)} ${units[i]}`;
}

export function formatSpeed(bytesPerSec: number): string {
	if (!Number.isFinite(bytesPerSec) || bytesPerSec <= 0) return '0 B/s';
	return `${formatBytes(bytesPerSec)}/s`;
}

export function formatEta(seconds: number): string {
	if (!Number.isFinite(seconds) || seconds < 0) return '';
	if (seconds < 1) return '<1s';
	return formatDuration(Math.ceil(seconds));
}

export function formatOS(os: string): string {
	switch (os?.toLowerCase()) {
		case 'windows':
			return 'Windows';
		case 'darwin':
			return 'macOS';
		case 'linux':
			return 'Linux';
		case 'android':
			return 'Android';
		default:
			return os || 'Unknown';
	}
}

export function formatDuration(seconds: number): string {
	if (!seconds || seconds < 0) return '0s';
	const h = Math.floor(seconds / 3600);
	const m = Math.floor((seconds % 3600) / 60);
	const s = Math.floor(seconds % 60);
	if (h > 0) return `${h}h ${m}m`;
	if (m > 0) return `${m}m ${s}s`;
	return `${s}s`;
}

export function meterClass(pct: number): string {
	if (pct >= 90) return 'bg-destructive';
	if (pct >= 70) return 'bg-warning';
	return 'bg-success';
}

export function encodeBMP(img: ImageData): Blob {
	const { width, height, data } = img;
	const rowStride = Math.ceil((width * 3) / 4) * 4;
	const pixelBytes = rowStride * height;
	const fileSize = 54 + pixelBytes;
	const buf = new ArrayBuffer(fileSize);
	const view = new DataView(buf);
	const out = new Uint8Array(buf);

	view.setUint16(0, 0x4d42, true);
	view.setUint32(2, fileSize, true);
	view.setUint32(10, 54, true);
	view.setUint32(14, 40, true);
	view.setInt32(18, width, true);
	view.setInt32(22, height, true);
	view.setUint16(26, 1, true);
	view.setUint16(28, 24, true);
	view.setUint32(34, pixelBytes, true);

	for (let y = 0; y < height; y++) {
		const dstRow = 54 + (height - 1 - y) * rowStride;
		const srcRow = y * width * 4;
		for (let x = 0; x < width; x++) {
			const s = srcRow + x * 4;
			const d = dstRow + x * 3;
			out[d] = data[s + 2];
			out[d + 1] = data[s + 1];
			out[d + 2] = data[s];
		}
	}
	return new Blob([buf], { type: 'image/bmp' });
}
