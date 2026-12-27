<script lang="ts">
	export interface ChartPoint {
		at: string;
		v: number;
		v2?: number;
	}

	interface Props {
		title: string;
		points: ChartPoint[];
		color?: string;
		color2?: string;
		label1?: string;
		label2?: string;
		maxY?: number;
		formatValue?: (v: number) => string;
		hoverTime?: number | null;
	}

	let {
		title,
		points,
		color = '#3b82f6',
		color2 = '#10b981',
		label1 = '',
		label2 = '',
		maxY,
		formatValue = (v: number) => `${v.toFixed(1)}%`,
		hoverTime = $bindable<number | null>(null)
	}: Props = $props();

	const W = 520;
	const H = 148;
	const PAD_L = 42;
	const PAD_R = 10;
	const PAD_T = 10;
	const PAD_B = 24;
	const PW = W - PAD_L - PAD_R;
	const PH = H - PAD_T - PAD_B;

	function parseUTC(at: string): number {
		if (!at) return NaN;
		const iso = at.includes('T') ? at : at.replace(' ', 'T') + 'Z';
		return Date.parse(iso);
	}

	function formatGap(ms: number): string {
		const s = Math.round(ms / 1000);
		if (s >= 86400) return `${Math.floor(s / 86400)}d ${Math.floor((s % 86400) / 3600)}h`;
		if (s >= 3600) return `${Math.floor(s / 3600)}h ${Math.floor((s % 3600) / 60)}m`;
		return `${Math.max(1, Math.round(s / 60))}m`;
	}

	function formatTick(ms: number, multiDay: boolean): string {
		const d = new Date(ms);
		const hh = String(d.getUTCHours()).padStart(2, '0');
		const mm = String(d.getUTCMinutes()).padStart(2, '0');
		if (!multiDay) return `${hh}:${mm}`;
		const mo = String(d.getUTCMonth() + 1).padStart(2, '0');
		const da = String(d.getUTCDate()).padStart(2, '0');
		return `${mo}-${da} ${hh}:${mm}`;
	}

	function formatFullUTC(ms: number): string {
		return new Date(ms).toISOString().replace('T', ' ').slice(0, 19);
	}

	const timed = $derived.by(() => {
		const out: { ts: number; at: string; v: number; v2?: number }[] = [];
		for (const p of points) {
			const ts = parseUTC(p.at);
			if (!Number.isNaN(ts)) out.push({ ts, at: p.at, v: p.v, v2: p.v2 });
		}
		return out;
	});

	const hasSecond = $derived(timed.some((p) => p.v2 !== undefined));

	const stats = $derived.by(() => {
		if (timed.length === 0) return null;
		let min = Infinity;
		let max = -Infinity;
		let sum = 0;
		let peakAt = '';
		let maxAll = 0;
		const deltas: number[] = [];
		for (let i = 0; i < timed.length; i++) {
			const p = timed[i];
			if (p.v < min) min = p.v;
			if (p.v > max) {
				max = p.v;
				peakAt = p.at;
			}
			if (p.v > maxAll) maxAll = p.v;
			if (p.v2 !== undefined && p.v2 > maxAll) maxAll = p.v2;
			sum += p.v;
			if (i > 0) {
				const d = p.ts - timed[i - 1].ts;
				if (d > 0) deltas.push(d);
			}
		}
		deltas.sort((a, b) => a - b);
		const medianStep = deltas.length > 0 ? deltas[Math.floor(deltas.length / 2)] : 30_000;
		const gapThreshold = Math.max(medianStep * 4, 5 * 60_000);
		const tMin = timed[0].ts;
		const tMax = timed[timed.length - 1].ts;
		const span = Math.max(1000, tMax - tMin);
		const multiDay = span > 20 * 3600_000;
		const cur = timed[timed.length - 1].v;
		const yMax = maxY ?? Math.max(1, maxAll * 1.15);
		return { min, max, avg: sum / timed.length, cur, peakAt, yMax, tMin, tMax, span, multiDay, gapThreshold };
	});

	function xForTime(ts: number, tMin: number, span: number): number {
		return PAD_L + ((ts - tMin) / span) * PW;
	}

	function yFor(v: number, yMax: number): number {
		const clamped = Math.max(0, Math.min(yMax, v));
		return PAD_T + PH - (clamped / yMax) * PH;
	}

	const geometry = $derived.by(() => {
		if (!stats || timed.length === 0) {
			return { lines1: [] as string[], areas1: [] as string[], lines2: [] as string[], gaps: [] as { x1: number; x2: number; dur: string }[] };
		}
		const baseY = (PAD_T + PH).toFixed(1);
		const lines1: string[] = [];
		const areas1: string[] = [];
		const lines2: string[] = [];
		const gaps: { x1: number; x2: number; dur: string }[] = [];

		let seg1: string[] = [];
		let seg2: string[] = [];
		let segStartX = '';
		let segLastX = '';

		const flushSeg = () => {
			if (seg1.length === 0) return;
			const l1 = `M ${seg1.join(' L ')}`;
			lines1.push(l1);
			if (seg1.length > 1) {
				areas1.push(`${l1} L ${segLastX},${baseY} L ${segStartX},${baseY} Z`);
			}
			if (hasSecond && seg2.length > 0) {
				lines2.push(`M ${seg2.join(' L ')}`);
			}
			seg1 = [];
			seg2 = [];
		};

		for (let i = 0; i < timed.length; i++) {
			const p = timed[i];
			if (i > 0 && p.ts - timed[i - 1].ts > stats.gapThreshold) {
				flushSeg();
				const gx1 = xForTime(timed[i - 1].ts, stats.tMin, stats.span);
				const gx2 = xForTime(p.ts, stats.tMin, stats.span);
				gaps.push({ x1: gx1, x2: gx2, dur: formatGap(p.ts - timed[i - 1].ts) });
			}
			const x = xForTime(p.ts, stats.tMin, stats.span).toFixed(1);
			const y1 = yFor(p.v, stats.yMax).toFixed(1);
			if (seg1.length === 0) segStartX = x;
			segLastX = x;
			seg1.push(`${x},${y1}`);
			if (hasSecond) {
				seg2.push(`${x},${yFor(p.v2 ?? 0, stats.yMax).toFixed(1)}`);
			}
		}
		flushSeg();
		return { lines1, areas1, lines2, gaps };
	});

	const hoverState = $derived.by(() => {
		if (hoverTime === null || !stats || timed.length === 0) return null;
		// Binary search nearest point in linear time
		let lo = 0;
		let hi = timed.length - 1;
		while (lo < hi) {
			const mid = (lo + hi) >> 1;
			if (timed[mid].ts < hoverTime) lo = mid + 1;
			else hi = mid;
		}
		let best = timed[lo];
		if (lo > 0 && Math.abs(timed[lo - 1].ts - hoverTime) < Math.abs(best.ts - hoverTime)) {
			best = timed[lo - 1];
		}
		const dist = Math.abs(best.ts - hoverTime);
		// If hovered inside an offline gap, show gap notice instead of snapping across days
		if (dist > stats.gapThreshold / 2) {
			return { inGap: true as const, ts: hoverTime, at: formatFullUTC(hoverTime) };
		}
		return { inGap: false as const, point: best };
	});

	function onMove(e: MouseEvent) {
		if (!stats || timed.length === 0) return;
		const svg = e.currentTarget as SVGSVGElement;
		const rect = svg.getBoundingClientRect();
		const relX = ((e.clientX - rect.left) / rect.width) * W;
		const norm = Math.max(0, Math.min(1, (relX - PAD_L) / PW));
		hoverTime = stats.tMin + norm * stats.span;
	}
</script>

<div class="rounded-md border border-border bg-surface p-3 space-y-2">
	<div class="flex flex-wrap items-center justify-between gap-2">
		<div class="flex items-center gap-2 min-w-0">
			<span class="text-xs font-semibold text-foreground">{title}</span>
			{#if label1}
				<span class="inline-flex items-center gap-1 text-[11px] text-muted-foreground">
					<span class="h-2 w-2 rounded-full" style={`background:${color}`}></span>{label1}
				</span>
			{/if}
			{#if hasSecond && label2}
				<span class="inline-flex items-center gap-1 text-[11px] text-muted-foreground">
					<span class="h-2 w-2 rounded-full" style={`background:${color2}`}></span>{label2}
				</span>
			{/if}
			{#if geometry.gaps.length > 0}
				<span class="text-[10px] px-1.5 py-0.5 rounded bg-warning/15 text-warning">
					{geometry.gaps.length} offline {geometry.gaps.length === 1 ? 'gap' : 'gaps'}
				</span>
			{/if}
		</div>
		{#if hoverState}
			{#if hoverState.inGap}
				<div class="text-[11px] font-mono tabular-nums text-warning bg-surface-alt px-2 py-0.5 rounded border border-border">
					{hoverState.at} · No data (offline)
				</div>
			{:else}
				<div class="text-[11px] font-mono tabular-nums text-foreground bg-surface-alt px-2 py-0.5 rounded border border-border">
					<span class="text-muted-foreground">{hoverState.point.at}</span>
					<span class="ml-2 font-semibold" style={`color:${color}`}>{formatValue(hoverState.point.v)}</span>
					{#if hoverState.point.v2 !== undefined}
						<span class="ml-2 font-semibold" style={`color:${color2}`}>{formatValue(hoverState.point.v2)}</span>
					{/if}
				</div>
			{/if}
		{:else if stats}
			<div class="flex items-center gap-2.5 text-[11px] tabular-nums text-muted-foreground">
				<span>Now <strong class="text-foreground">{formatValue(stats.cur)}</strong></span>
				<span>Avg <strong class="text-foreground">{formatValue(stats.avg)}</strong></span>
				<span title={`Peak at ${stats.peakAt}`}>Peak <strong class="text-foreground">{formatValue(stats.max)}</strong></span>
			</div>
		{/if}
	</div>

	{#if timed.length === 0 || !stats}
		<div class="h-[148px] flex items-center justify-center text-xs text-muted-foreground">
			No samples in selected time range.
		</div>
	{:else}
		<svg
			viewBox={`0 0 ${W} ${H}`}
			class="w-full h-[148px] select-none cursor-crosshair"
			role="img"
			aria-label={title}
			onmousemove={onMove}
			onmouseleave={() => (hoverTime = null)}
		>
			{#each [0, 0.25, 0.5, 0.75, 1] as frac}
				{@const y = PAD_T + PH * (1 - frac)}
				<line x1={PAD_L} y1={y} x2={W - PAD_R} y2={y} stroke="currentColor" stroke-opacity="0.1" stroke-width="1" />
				<text x={PAD_L - 4} y={y + 3} text-anchor="end" fill="currentColor" fill-opacity="0.5" font-size="9">
					{formatValue(stats.yMax * frac)}
				</text>
			{/each}

			{#each geometry.gaps as g}
				<rect x={g.x1} y={PAD_T} width={Math.max(2, g.x2 - g.x1)} height={PH} fill="currentColor" fill-opacity="0.06" />
				<line x1={g.x1} y1={PAD_T} x2={g.x1} y2={PAD_T + PH} stroke="currentColor" stroke-opacity="0.18" stroke-dasharray="2 2" stroke-width="1" />
				<line x1={g.x2} y1={PAD_T} x2={g.x2} y2={PAD_T + PH} stroke="currentColor" stroke-opacity="0.18" stroke-dasharray="2 2" stroke-width="1" />
				{#if g.x2 - g.x1 > 38}
					<text x={(g.x1 + g.x2) / 2} y={PAD_T + PH / 2 + 3} text-anchor="middle" fill="currentColor" fill-opacity="0.45" font-size="9">
						gap {g.dur}
					</text>
				{/if}
			{/each}

			{#each geometry.areas1 as a}
				<path d={a} fill={color} fill-opacity="0.14" />
			{/each}
			{#each geometry.lines1 as l}
				<path d={l} fill="none" stroke={color} stroke-width="1.8" stroke-linejoin="round" stroke-linecap="round" />
			{/each}
			{#each geometry.lines2 as l2}
				<path d={l2} fill="none" stroke={color2} stroke-width="1.6" stroke-linejoin="round" stroke-linecap="round" />
			{/each}

			{#if hoverState}
				{#if hoverState.inGap}
					{@const gx = xForTime(hoverState.ts, stats.tMin, stats.span)}
					<line x1={gx} y1={PAD_T} x2={gx} y2={PAD_T + PH} stroke="#f59e0b" stroke-opacity="0.6" stroke-dasharray="3 3" stroke-width="1" />
				{:else}
					{@const hx = xForTime(hoverState.point.ts, stats.tMin, stats.span)}
					{@const hy1 = yFor(hoverState.point.v, stats.yMax)}
					<line x1={hx} y1={PAD_T} x2={hx} y2={PAD_T + PH} stroke="currentColor" stroke-opacity="0.35" stroke-dasharray="3 3" stroke-width="1" />
					<circle cx={hx} cy={hy1} r="3.5" fill={color} stroke="white" stroke-width="1" />
					{#if hoverState.point.v2 !== undefined}
						<circle cx={hx} cy={yFor(hoverState.point.v2, stats.yMax)} r="3.5" fill={color2} stroke="white" stroke-width="1" />
					{/if}
				{/if}
			{/if}

			{#each [0, 0.25, 0.5, 0.75, 1] as tf}
				{@const tx = PAD_L + tf * PW}
				{@const tVal = stats.tMin + tf * stats.span}
				<text
					x={tx}
					y={H - 6}
					text-anchor={tf === 0 ? 'start' : tf === 1 ? 'end' : 'middle'}
					fill="currentColor"
					fill-opacity="0.5"
					font-size="9"
				>
					{formatTick(tVal, stats.multiDay)}
				</text>
			{/each}
		</svg>
	{/if}
</div>
