import { base } from '$app/paths';

export class PcmPlayer {
	private ctx: AudioContext | null = null;
	private workletNode: AudioWorkletNode | null = null;
	private scriptNode: ScriptProcessorNode | null = null;
	private pending: Float32Array[] = [];
	private ready = false;
	private closed = false;
	private prevInSample = 0;
	private fracPos = 0;

	private fbCap = 28800;
	private fbRing = new Float32Array(28800);
	private fbR = 0;
	private fbW = 0;
	private fbCount = 0;
	private fbPrimed = false;
	private fbLast = 0;

	constructor(private defaultRate = 24000) {
		this.ctx = new AudioContext();
		if (this.ctx.audioWorklet) void this.initWorklet();
		else this.initScriptFallback();
	}

	private async initWorklet() {
		if (!this.ctx || this.closed) return;
		try {
			await this.ctx.audioWorklet.addModule(`${base}/pcm-ring.worklet.js`);
			if (this.closed || !this.ctx) return;
			this.workletNode = new AudioWorkletNode(this.ctx, 'noduno-pcm-ring', {
				numberOfInputs: 0,
				numberOfOutputs: 1,
				outputChannelCount: [1]
			});
			this.workletNode.connect(this.ctx.destination);
			this.ready = true;
			for (const chunk of this.pending) this.workletNode.port.postMessage(chunk, [chunk.buffer]);
			this.pending = [];
		} catch {
			if (!this.closed) this.initScriptFallback();
		}
	}

	private initScriptFallback() {
		if (!this.ctx || this.closed) return;
		const outRate = this.ctx.sampleRate;
		this.fbCap = Math.max(8192, Math.floor(outRate * 0.6));
		this.fbRing = new Float32Array(this.fbCap);
		this.fbR = 0; this.fbW = 0; this.fbCount = 0; this.fbPrimed = false;
		const preFill = Math.floor(outRate * 0.08);
		const node = this.ctx.createScriptProcessor(1024, 0, 1);
		node.onaudioprocess = (ev) => {
			const out = ev.outputBuffer.getChannelData(0);
			if (!this.fbPrimed) {
				if (this.fbCount < preFill) { out.fill(0); return; }
				this.fbPrimed = true;
			}
			for (let i = 0; i < out.length; i++) {
				if (this.fbCount > 0) {
					this.fbLast = this.fbRing[this.fbR];
					this.fbR = (this.fbR + 1) % this.fbCap;
					this.fbCount--;
					out[i] = this.fbLast;
				} else {
					this.fbLast *= 0.9;
					out[i] = this.fbLast;
				}
			}
		};
		node.connect(this.ctx.destination);
		this.scriptNode = node;
		this.ready = true;
		for (const chunk of this.pending) this.pushFallback(chunk);
		this.pending = [];
	}

	private pushFallback(samples: Float32Array) {
		const len = samples.length;
		if (len >= this.fbCap) {
			const off = len - this.fbCap;
			for (let i = 0; i < this.fbCap; i++) this.fbRing[i] = samples[off + i];
			this.fbR = 0; this.fbW = 0; this.fbCount = this.fbCap; this.fbPrimed = true;
			return;
		}
		const free = this.fbCap - this.fbCount;
		if (len > free) {
			const drop = len - free;
			this.fbR = (this.fbR + drop) % this.fbCap;
			this.fbCount -= drop;
		}
		for (let i = 0; i < len; i++) {
			this.fbRing[this.fbW] = samples[i];
			this.fbW = (this.fbW + 1) % this.fbCap;
		}
		this.fbCount += len;
	}

	private decodeAndResample(pcm: Uint8Array, inRate: number, channels: number): Float32Array {
		const outRate = this.ctx?.sampleRate ?? inRate;
		const frames = Math.floor(pcm.byteLength / (2 * channels));
		if (frames <= 0) return new Float32Array(0);
		const view = new DataView(pcm.buffer, pcm.byteOffset, pcm.byteLength);
		const mono = new Float32Array(frames);
		for (let i = 0; i < frames; i++) {
			let sum = 0;
			for (let ch = 0; ch < channels; ch++) sum += view.getInt16((i * channels + ch) * 2, true) / 32768;
			mono[i] = sum / channels;
		}
		if (inRate === outRate) {
			this.prevInSample = mono[frames - 1];
			return mono;
		}
		const step = inRate / outRate;
		const resampled = new Float32Array(Math.max(1, Math.ceil((frames - this.fracPos) / step) + 2));
		let outIdx = 0;
		let pos = this.fracPos;
		while (pos < frames) {
			const i0 = Math.floor(pos);
			const frac = pos - i0;
			const s0 = i0 === 0 ? this.prevInSample : mono[i0 - 1];
			resampled[outIdx++] = s0 + (mono[i0] - s0) * frac;
			pos += step;
		}
		this.fracPos = pos - frames;
		this.prevInSample = mono[frames - 1];
		return resampled.subarray(0, outIdx);
	}

	write(pcm: Uint8Array, rate?: number, channels = 1) {
		if (this.closed || !this.ctx || pcm.byteLength < 2) return;
		if (this.ctx.state === 'suspended') void this.ctx.resume();
		const samples = this.decodeAndResample(pcm, rate || this.defaultRate, channels);
		if (samples.length === 0) return;
		if (!this.ready) {
			this.pending.push(samples.slice());
			return;
		}
		if (this.workletNode) {
			const copy = samples.slice();
			this.workletNode.port.postMessage(copy, [copy.buffer]);
		} else if (this.scriptNode) {
			this.pushFallback(samples);
		}
	}

	close() {
		this.closed = true;
		this.pending = [];
		this.workletNode?.disconnect();
		this.workletNode = null;
		if (this.scriptNode) {
			this.scriptNode.disconnect();
			this.scriptNode.onaudioprocess = null;
			this.scriptNode = null;
		}
		if (this.ctx) {
			void this.ctx.close();
			this.ctx = null;
		}
	}
}
