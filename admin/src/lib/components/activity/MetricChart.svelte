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
		hoverIndex?: number | null;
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
		hoverIndex = $bindable<number | null>(null)
	}: Props = $props();

	const W = 520;
	const H = 140;
	const PAD_L = 38;
	const PAD_R = 8;
	const PAD_T = 10;
	const PAD_B = 22;
	const PW = W - PAD_L - PAD_R;
	const PH = H - PAD_T - PAD_B;

	const hasSecond = $derived(points.some((p) => p.v2 !== undefined));

	const stats = $derived.by(() => {
		if (points.length === 0) return null;
		let min = Infinity;
		let max = -Infinity;
		let sum = 0;
		let peakAt = '';
		let maxAll = 0;
		for (const p of points) {
			if (p.v < min) min = p.v;
			if (p.v > max) {
				max = p.v;
				peakAt = p.at;
			}
			if (p.v > maxAll) maxAll = p.v;
			if (p.v2 !== undefined && p.v2 > maxAll) maxAll = p.v2;
			sum += p.v;
		}
		const cur = points[points.length - 1].v;
		const cur2 = points[points.length - 1].v2;
		const yMax = maxY ?? Math.max(1, maxAll * 1.15);
		return { min, max, avg: sum / points.length, cur, cur2, peakAt, yMax };
	});

	function xFor(i: number, n: number): number {
		if (n <= 1) return PAD_L + PW / 2;
		return PAD_L + (i / (n - 1)) * PW;
	}

	function yFor(v: number, yMax: number): number {
		const clamped = Math.max(0, Math.min(yMax, v));
		return PAD_T + PH - (clamped / yMax) * PH;
	}

	const paths = $derived.by(() => {
		if (!stats || points.length === 0) return { line1: '', area1: '', line2: '' };
		const n = points.length;
		const pts1 = points.map((p, i) => `${xFor(i, n).toFixed(1)},${yFor(p.v, stats.yMax).toFixed(1)}`);
		const line1 = `M ${pts1.join(' L ')}`;
		const firstX = xFor(0, n).toFixed(1);
		const lastX = xFor(n - 1, n).toFixed(1);
		const baseY = (PAD_T + PH).toFixed(1);
		const area1 = `${line1} L ${lastX},${baseY} L ${firstX},${baseY} Z`;
		let line2 = '';
		if (hasSecond) {
			const pts2 = points.map((p, i) => `${xFor(i, n).toFixed(1)},${yFor(p.v2 ?? 0, stats.yMax).toFixed(1)}`);
			line2 = `M ${pts2.join(' L ')}`;
		}
		return { line1, area1, line2 };
	});

	const hovered = $derived(
		hoverIndex !== null && hoverIndex >= 0 && hoverIndex < points.length ? points[hoverIndex] : null
	);

	function onMove(e: MouseEvent) {
		if (points.length === 0) return;
		const svg = e.currentTarget as SVGSVGElement;
		const rect = svg.getBoundingClientRect();
		const relX = ((e.clientX - rect.left) / rect.width) * W;
		const norm = Math.max(0, Math.min(1, (relX - PAD_L) / PW));
		hoverIndex = Math.round(norm * (points.length - 1));
	}

	function shortTime(at: string): string {
		return at.length > 11 ? at.slice(11, 16) : at;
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
		</div>
		{#if hovered}
			<div class="text-[11px] font-mono tabular-nums text-foreground bg-surface-alt px-2 py-0.5 rounded border border-border">
				<span class="text-muted-foreground">{hovered.at}</span>
				<span class="ml-2 font-semibold" style={`color:${color}`}>{formatValue(hovered.v)}</span>
				{#if hovered.v2 !== undefined}
					<span class="ml-2 font-semibold" style={`color:${color2}`}>{formatValue(hovered.v2)}</span>
				{/if}
			</div>
		{:else if stats}
			<div class="flex items-center gap-2.5 text-[11px] tabular-nums text-muted-foreground">
				<span>Now <strong class="text-foreground">{formatValue(stats.cur)}</strong></span>
				<span>Avg <strong class="text-foreground">{formatValue(stats.avg)}</strong></span>
				<span title={`Peak at ${stats.peakAt}`}>Peak <strong class="text-foreground">{formatValue(stats.max)}</strong></span>
			</div>
		{/if}
	</div>

	{#if points.length === 0 || !stats}
		<div class="h-[140px] flex items-center justify-center text-xs text-muted-foreground">
			No samples in selected time range.
		</div>
	{:else}
		<svg
			viewBox={`0 0 ${W} ${H}`}
			class="w-full h-[140px] select-none cursor-crosshair"
			role="img"
			aria-label={title}
			onmousemove={onMove}
			onmouseleave={() => (hoverIndex = null)}
		>
			{#each [0, 0.25, 0.5, 0.75, 1] as frac}
				{@const y = PAD_T + PH * (1 - frac)}
				<line x1={PAD_L} y1={y} x2={W - PAD_R} y2={y} stroke="currentColor" stroke-opacity="0.1" stroke-width="1" />
				<text x={PAD_L - 4} y={y + 3} text-anchor="end" fill="currentColor" fill-opacity="0.5" font-size="9">
					{formatValue(stats.yMax * frac)}
				</text>
			{/each}

			<path d={paths.area1} fill={color} fill-opacity="0.14" />
			<path d={paths.line1} fill="none" stroke={color} stroke-width="1.8" stroke-linejoin="round" stroke-linecap="round" />

			{#if paths.line2}
				<path d={paths.line2} fill="none" stroke={color2} stroke-width="1.6" stroke-linejoin="round" stroke-linecap="round" />
			{/if}

			{#if hovered && hoverIndex !== null}
				{@const hx = xFor(hoverIndex, points.length)}
				{@const hy1 = yFor(hovered.v, stats.yMax)}
				<line x1={hx} y1={PAD_T} x2={hx} y2={PAD_T + PH} stroke="currentColor" stroke-opacity="0.35" stroke-dasharray="3 3" stroke-width="1" />
				<circle cx={hx} cy={hy1} r="3.5" fill={color} stroke="white" stroke-width="1" />
				{#if hovered.v2 !== undefined}
					<circle cx={hx} cy={yFor(hovered.v2, stats.yMax)} r="3.5" fill={color2} stroke="white" stroke-width="1" />
				{/if}
			{/if}

			<text x={PAD_L} y={H - 5} text-anchor="start" fill="currentColor" fill-opacity="0.5" font-size="9">
				{shortTime(points[0].at)}
			</text>
			{#if points.length > 2}
				<text x={PAD_L + PW / 2} y={H - 5} text-anchor="middle" fill="currentColor" fill-opacity="0.5" font-size="9">
					{shortTime(points[Math.floor(points.length / 2)].at)}
				</text>
			{/if}
			<text x={W - PAD_R} y={H - 5} text-anchor="end" fill="currentColor" fill-opacity="0.5" font-size="9">
				{shortTime(points[points.length - 1].at)}
			</text>
		</svg>
	{/if}
</div>
