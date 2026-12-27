import type { ParsedMediaFrame } from './frames';

export function isH264WebCodecsSupported(): boolean {
	return typeof window !== 'undefined' && typeof VideoDecoder !== 'undefined' && typeof EncodedVideoChunk !== 'undefined';
}

// Parse SPS NAL unit in an Annex-B buffer to build the exact avc1.PPCCLL codec string.
function codecFromAnnexB(data: Uint8Array): string {
	const hex = (b: number) => b.toString(16).padStart(2, '0');
	for (let i = 0; i + 7 < data.length; i++) {
		let nalStart = -1;
		if (data[i] === 0 && data[i + 1] === 0 && data[i + 2] === 1) {
			nalStart = i + 3;
		} else if (data[i] === 0 && data[i + 1] === 0 && data[i + 2] === 0 && data[i + 3] === 1) {
			nalStart = i + 4;
		}
		if (nalStart >= 0 && nalStart + 3 < data.length && (data[nalStart] & 0x1f) === 7) {
			return `avc1.${hex(data[nalStart + 1])}${hex(data[nalStart + 2])}${hex(data[nalStart + 3])}`;
		}
	}
	return 'avc1.42e033';
}

export class H264CanvasDecoder {
	private decoder: VideoDecoder | null = null;
	private codec = '';
	private width = 0;
	private height = 0;
	private hasKey = false;
	private ts = 0;

	constructor(
		private getCanvas: () => HTMLCanvasElement | null,
		private onDecoded: () => void,
		private onNeedKey: () => void
	) {}

	private ensureDecoder(w: number, h: number, codec: string): boolean {
		if (!isH264WebCodecsSupported()) return false;
		if (
			this.decoder &&
			this.decoder.state === 'configured' &&
			this.width === w &&
			this.height === h &&
			this.codec === codec
		) {
			return true;
		}
		this.close();
		this.width = w;
		this.height = h;
		this.codec = codec;
		this.hasKey = false;
		try {
			this.decoder = new VideoDecoder({
				output: (vf) => {
					const canvas = this.getCanvas();
					if (canvas) {
						if (canvas.width !== vf.displayWidth || canvas.height !== vf.displayHeight) {
							canvas.width = vf.displayWidth;
							canvas.height = vf.displayHeight;
						}
						const ctx = canvas.getContext('2d', { alpha: false });
						if (ctx) {
							ctx.drawImage(vf, 0, 0);
							this.onDecoded();
						}
					}
					vf.close();
				},
				error: () => {
					this.close();
					this.onNeedKey();
				}
			});
			this.decoder.configure({
				codec,
				codedWidth: w,
				codedHeight: h,
				optimizeForLatency: true,
				hardwareAcceleration: 'no-preference'
			});
			return true;
		} catch {
			this.close();
			return false;
		}
	}

	decode(frame: ParsedMediaFrame): boolean {
		if (frame.format !== 'h264' || frame.data.byteLength === 0) return false;
		const isKey = !frame.patch;
		if (!this.hasKey && !isKey) {
			this.onNeedKey();
			return false;
		}
		const targetCodec = isKey ? codecFromAnnexB(frame.data) : this.codec || 'avc1.42e033';
		if (!this.ensureDecoder(frame.width, frame.height, targetCodec) || !this.decoder) return false;
		if (isKey) this.hasKey = true;
		try {
			this.ts += 16666;
			this.decoder.decode(
				new EncodedVideoChunk({
					type: isKey ? 'key' : 'delta',
					timestamp: this.ts,
					data: frame.data
				})
			);
			return true;
		} catch {
			this.close();
			this.onNeedKey();
			return false;
		}
	}

	close() {
		this.hasKey = false;
		this.codec = '';
		if (this.decoder) {
			try {
				this.decoder.close();
			} catch {
				// ignore
			}
			this.decoder = null;
		}
	}
}
