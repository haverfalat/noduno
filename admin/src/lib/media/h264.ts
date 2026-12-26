import type { ParsedMediaFrame } from './frames';

export function isH264WebCodecsSupported(): boolean {
	return typeof window !== 'undefined' && typeof VideoDecoder !== 'undefined' && typeof EncodedVideoChunk !== 'undefined';
}

export class H264CanvasDecoder {
	private decoder: VideoDecoder | null = null;
	private width = 0;
	private height = 0;
	private hasKey = false;
	private ts = 0;

	constructor(
		private getCanvas: () => HTMLCanvasElement | null,
		private onDecoded: () => void,
		private onNeedKey: () => void
	) {}

	private ensureDecoder(w: number, h: number): boolean {
		if (!isH264WebCodecsSupported()) return false;
		if (this.decoder && this.decoder.state === 'configured' && this.width === w && this.height === h) {
			return true;
		}
		this.close();
		this.width = w;
		this.height = h;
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
					this.hasKey = false;
					this.onNeedKey();
				}
			});
			this.decoder.configure({
				codec: 'avc1.42001f',
				codedWidth: w,
				codedHeight: h,
				optimizeForLatency: true,
				hardwareAcceleration: 'prefer-hardware'
			});
			return true;
		} catch {
			this.close();
			return false;
		}
	}

	decode(frame: ParsedMediaFrame): boolean {
		if (frame.format !== 'h264' || frame.data.byteLength === 0) return false;
		if (!this.ensureDecoder(frame.width, frame.height) || !this.decoder) return false;
		const isKey = !frame.patch;
		if (!this.hasKey && !isKey) {
			this.onNeedKey();
			return false;
		}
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
			this.hasKey = false;
			this.onNeedKey();
			return false;
		}
	}

	close() {
		this.hasKey = false;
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
