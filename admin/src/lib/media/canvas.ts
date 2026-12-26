import { TILE_COLUMNS, TILE_MARKER, TILE_SIDE, type ParsedMediaFrame } from './frames';

export async function drawMediaFrame(
	canvas: HTMLCanvasElement,
	frame: ParsedMediaFrame,
	rotateDeg = 0
): Promise<boolean> {
	const ctx = canvas.getContext('2d', { alpha: false });
	if (!ctx) return false;
	const mime = frame.format === 'png' ? 'image/png' : 'image/jpeg';

	if (frame.patch && frame.x === TILE_MARKER) {
		const count = frame.y;
		const headerBytes = count * 4;
		if (count <= 0 || frame.data.byteLength <= headerBytes) return false;
		if (canvas.width !== frame.width || canvas.height !== frame.height) return false;
		const view = new DataView(frame.data.buffer, frame.data.byteOffset, headerBytes);
		const imgBytes = frame.data.slice(headerBytes);
		const bmp = await createImageBitmap(new Blob([imgBytes], { type: mime }));
		try {
			const cols = Math.min(TILE_COLUMNS, count);
			for (let i = 0; i < count; i++) {
				const dx = view.getUint16(i * 4, false);
				const dy = view.getUint16(i * 4 + 2, false);
				const sx = (i % cols) * TILE_SIDE;
				const sy = Math.floor(i / cols) * TILE_SIDE;
				const w = Math.min(TILE_SIDE, frame.width - dx, bmp.width - sx);
				const h = Math.min(TILE_SIDE, frame.height - dy, bmp.height - sy);
				if (w > 0 && h > 0) ctx.drawImage(bmp, sx, sy, w, h, dx, dy, w, h);
			}
		} finally {
			bmp.close();
		}
		return true;
	}

	const copy = frame.data.slice();
	const bmp = await createImageBitmap(new Blob([copy], { type: mime }));
	try {
		if (frame.patch) {
			if (canvas.width !== frame.width || canvas.height !== frame.height) return false;
			ctx.drawImage(bmp, frame.x, frame.y);
			return true;
		}
		const rot = ((rotateDeg % 360) + 360) % 360;
		const targetW = rot === 90 || rot === 270 ? bmp.height : bmp.width;
		const targetH = rot === 90 || rot === 270 ? bmp.width : bmp.height;
		if (canvas.width !== targetW || canvas.height !== targetH) {
			canvas.width = targetW;
			canvas.height = targetH;
		}
		if (rot === 0) {
			ctx.drawImage(bmp, 0, 0);
		} else {
			ctx.save();
			ctx.translate(targetW / 2, targetH / 2);
			ctx.rotate((rot * Math.PI) / 180);
			ctx.drawImage(bmp, -bmp.width / 2, -bmp.height / 2);
			ctx.restore();
		}
		return true;
	} finally {
		bmp.close();
	}
}

export class FrameQueue {
	private queue: ParsedMediaFrame[] = [];
	private running = false;
	private closed = false;

	constructor(private render: (frame: ParsedMediaFrame) => Promise<void>) {}

	get pending(): number {
		return this.queue.length;
	}

	push(frame: ParsedMediaFrame) {
		if (this.closed) return;
		if (!frame.patch) this.queue.length = 0;
		else if (this.queue.length > 24) this.queue.shift();
		this.queue.push(frame);
		if (!this.running) void this.drain();
	}

	private async drain() {
		this.running = true;
		try {
			while (!this.closed && this.queue.length > 0) {
				await this.render(this.queue.shift()!);
			}
		} finally {
			this.running = false;
		}
	}

	clear() {
		this.queue.length = 0;
	}

	close() {
		this.closed = true;
		this.queue.length = 0;
	}
}
