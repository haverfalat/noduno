<script lang="ts">
	import * as echarts from 'echarts';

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
		group?: string;
		formatValue?: (v: number) => string;
		subtitle?: string;
	}

	let {
		title,
		points,
		color = '#3b82f6',
		color2 = '#10b981',
		label1 = 'Value',
		label2 = 'Value 2',
		maxY,
		group = 'noduno-metrics',
		formatValue = (v: number) => `${v.toFixed(1)}%`,
		subtitle = ''
	}: Props = $props();

	let container = $state<HTMLDivElement | null>(null);
	let chart: echarts.ECharts | null = null;
	let resizeObs: ResizeObserver | null = null;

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

	function buildOption(): echarts.EChartsOption {
		const isDark = typeof document !== 'undefined' && document.documentElement.classList.contains('dark');
		const textColor = isDark ? '#94a3b8' : '#475569';
		const gridColor = isDark ? 'rgba(148,163,184,0.12)' : 'rgba(71,85,105,0.12)';
		const tooltipBg = isDark ? '#161d29' : '#ffffff';
		const tooltipBorder = isDark ? '#2a364a' : '#d2dbe6';
		const tooltipText = isDark ? '#e2e8f0' : '#0f172a';

		const timed: { ts: number; v: number; v2?: number }[] = [];
		const deltas: number[] = [];
		for (const p of points) {
			const ts = parseUTC(p.at);
			if (Number.isNaN(ts)) continue;
			timed.push({ ts, v: p.v, v2: p.v2 });
			if (timed.length > 1) {
				const d = ts - timed[timed.length - 2].ts;
				if (d > 0) deltas.push(d);
			}
		}
		deltas.sort((a, b) => a - b);
		const medianStep = deltas.length > 0 ? deltas[Math.floor(deltas.length / 2)] : 30_000;
		const gapThreshold = Math.max(medianStep * 4, 5 * 60_000);
		const hasSecond = timed.some((p) => p.v2 !== undefined);

		const s1: [number, number | null][] = [];
		const s2: [number, number | null][] = [];
		for (let i = 0; i < timed.length; i++) {
			const cur = timed[i];
			if (i > 0 && cur.ts - timed[i - 1].ts > gapThreshold) {
				// Insert a null point so ECharts breaks the line cleanly without highlighting the gap
				s1.push([timed[i - 1].ts + 1, null]);
				if (hasSecond) s2.push([timed[i - 1].ts + 1, null]);
			}
			s1.push([cur.ts, cur.v]);
			if (hasSecond) s2.push([cur.ts, cur.v2 ?? 0]);
		}

		const series: echarts.SeriesOption[] = [
			{
				name: label1,
				type: 'line',
				showSymbol: false,
				symbolSize: 5,
				smooth: false,
				connectNulls: false,
				lineStyle: { color, width: 1.8 },
				itemStyle: { color },
				areaStyle: {
					color: new echarts.graphic.LinearGradient(0, 0, 0, 1, [
						{ offset: 0, color: `${color}33` },
						{ offset: 1, color: `${color}02` }
					])
				},
				data: s1
			}
		];

		if (hasSecond) {
			series.push({
				name: label2,
				type: 'line',
				showSymbol: false,
				symbolSize: 5,
				smooth: false,
				connectNulls: false,
				lineStyle: { color: color2, width: 1.6 },
				itemStyle: { color: color2 },
				data: s2
			});
		}

		return {
			animation: false,
			backgroundColor: 'transparent',
			grid: { left: 52, right: 12, top: 12, bottom: 26 },
			tooltip: {
				trigger: 'axis',
				confine: true,
				backgroundColor: tooltipBg,
				borderColor: tooltipBorder,
				textStyle: { color: tooltipText, fontSize: 11 },
				axisPointer: {
					type: 'line',
					lineStyle: { color: textColor, opacity: 0.45, type: 'dashed' }
				},
				formatter: (params: unknown) => {
					const list = Array.isArray(params) ? params : [];
					if (list.length === 0) return '';
					const first = list[0] as { axisValue?: number; dataIndex?: number };
					const ts = Number(first.axisValue);
					if (Number.isNaN(ts)) return '';
					const header = new Date(ts).toISOString().replace('T', ' ').slice(0, 19) + ' UTC';
					const lines = [`<div style="font-family:monospace;color:${textColor};margin-bottom:3px">${header}</div>`];
					for (const item of list) {
						const it = item as { seriesName: string; marker: string; value: [number, number | null] };
						if (it.value?.[1] === null || it.value?.[1] === undefined) continue;
						lines.push(
							`<div style="display:flex;justify-content:space-between;gap:12px"><span>${it.marker}${it.seriesName}</span><strong>${formatValue(it.value[1])}</strong></div>`
						);
					}
					if (typeof first.dataIndex === 'number' && first.dataIndex > 0) {
						const idx = first.dataIndex;
						const prev = s1[idx - 1];
						const cur = s1[idx];
						if (cur && prev && prev[1] === null && idx >= 2 && s1[idx - 2]?.[0]) {
							lines.push(`<div style="color:${textColor};margin-top:3px;font-size:10px">After ${formatGap(cur[0] - s1[idx - 2][0])} gap</div>`);
						}
					}
					return lines.join('');
				}
			},
			xAxis: {
				type: 'time',
				axisLine: { lineStyle: { color: gridColor } },
				axisTick: { show: false },
				axisLabel: { color: textColor, fontSize: 10 },
				splitLine: { show: false }
			},
			yAxis: {
				type: 'value',
				min: 0,
				max: maxY,
				axisLabel: {
					color: textColor,
					fontSize: 10,
					formatter: (v: number) => formatValue(v)
				},
				splitLine: { lineStyle: { color: gridColor } }
			},
			dataZoom: [
				{ type: 'inside', xAxisIndex: 0, filterMode: 'none' }
			],
			series
		};
	}

	$effect(() => {
		const el = container;
		if (!el) return;
		const inst = echarts.init(el);
		chart = inst;
		if (group) {
			inst.group = group;
			echarts.connect(group);
		}
		inst.setOption(buildOption());

		const obs = new ResizeObserver(() => inst.resize());
		obs.observe(el);
		resizeObs = obs;

		return () => {
			obs.disconnect();
			if (resizeObs === obs) resizeObs = null;
			inst.dispose();
			if (chart === inst) chart = null;
		};
	});

	$effect(() => {
		// Re-render whenever points, title, colors, or limits change
		void points;
		void color;
		void color2;
		void maxY;
		if (chart) {
			chart.setOption(buildOption(), true);
		}
	});
</script>

<div class="rounded-md border border-border bg-surface p-3 space-y-1.5">
	<div class="flex flex-wrap items-center justify-between gap-2">
		<div class="flex items-center gap-2 min-w-0">
			<span class="text-xs font-semibold text-foreground">{title}</span>
			{#if points.some((p) => p.v2 !== undefined)}
				<span class="inline-flex items-center gap-1 text-[11px] text-muted-foreground">
					<span class="h-2 w-2 rounded-full" style={`background:${color}`}></span>{label1}
				</span>
				<span class="inline-flex items-center gap-1 text-[11px] text-muted-foreground">
					<span class="h-2 w-2 rounded-full" style={`background:${color2}`}></span>{label2}
				</span>
			{/if}
		</div>
		{#if subtitle}
			<span class="text-[11px] text-muted-foreground tabular-nums">{subtitle}</span>
		{/if}
	</div>

	{#if points.length === 0}
		<div class="h-[175px] flex items-center justify-center text-xs text-muted-foreground">
			No samples in selected time range.
		</div>
	{:else}
		<div bind:this={container} class="w-full h-[175px]"></div>
	{/if}
</div>
