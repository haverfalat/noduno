import { Mp3Encoder } from '@breezystack/lamejs';

export function encodeMp3(chunks: Uint8Array[], sampleRate: number, channels = 1): Blob {
	let totalBytes = 0;
	for (const c of chunks) totalBytes += c.byteLength;
	const merged = new Uint8Array(totalBytes);
	let off = 0;
	for (const c of chunks) {
		merged.set(c, off);
		off += c.byteLength;
	}

	const sampleCount = Math.floor(totalBytes / 2);
	const samples = new Int16Array(merged.buffer, merged.byteOffset, sampleCount);
	const encoder = new Mp3Encoder(channels, sampleRate || 24000, 128);
	const mp3Parts: Uint8Array[] = [];
	const block = 1152;

	for (let i = 0; i < samples.length; i += block) {
		const slice = samples.subarray(i, Math.min(i + block, samples.length));
		const encoded = encoder.encodeBuffer(slice);
		if (encoded.length > 0) mp3Parts.push(new Uint8Array(encoded));
	}
	const flushed = encoder.flush();
	if (flushed.length > 0) mp3Parts.push(new Uint8Array(flushed));

	return new Blob(mp3Parts as BlobPart[], { type: 'audio/mpeg' });
}
