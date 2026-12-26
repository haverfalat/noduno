class PcmRingProcessor extends AudioWorkletProcessor {
	constructor() {
		super();
		this.cap = Math.max(8192, Math.floor(sampleRate * 0.6));
		this.ring = new Float32Array(this.cap);
		this.r = 0;
		this.w = 0;
		this.count = 0;
		this.primed = false;
		this.lastSample = 0;
		this.preFill = Math.floor(sampleRate * 0.08);
		this.port.onmessage = (e) => {
			const s = e.data;
			if (!s || !s.length) return;
			const len = s.length;
			if (len >= this.cap) {
				const off = len - this.cap;
				for (let i = 0; i < this.cap; i++) this.ring[i] = s[off + i];
				this.r = 0;
				this.w = 0;
				this.count = this.cap;
				this.primed = true;
				return;
			}
			const free = this.cap - this.count;
			if (len > free) {
				const drop = len - free;
				this.r = (this.r + drop) % this.cap;
				this.count -= drop;
			}
			for (let i = 0; i < len; i++) {
				this.ring[this.w] = s[i];
				this.w = (this.w + 1) % this.cap;
			}
			this.count += len;
		};
	}

	process(_inputs, outputs) {
		const out = outputs[0]?.[0];
		if (!out) return true;
		if (!this.primed) {
			if (this.count < this.preFill) {
				out.fill(0);
				return true;
			}
			this.primed = true;
		}
		for (let i = 0; i < out.length; i++) {
			if (this.count > 0) {
				this.lastSample = this.ring[this.r];
				this.r = (this.r + 1) % this.cap;
				this.count--;
				out[i] = this.lastSample;
			} else {
				this.lastSample *= 0.9;
				out[i] = this.lastSample;
			}
		}
		return true;
	}
}

registerProcessor('noduno-pcm-ring', PcmRingProcessor);
