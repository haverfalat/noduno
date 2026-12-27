<script lang="ts">
	import { RefreshCw, Search, Download, ChevronLeft, ChevronRight } from 'lucide-svelte';
	import { api } from '$api/client';
	import { inventory } from '$stores/inventory.svelte';
	import { saveWithDialog } from '$utils/save';
	import Button from '$components/ui/Button.svelte';
	import Badge from '$components/ui/Badge.svelte';
	import Input from '$components/ui/Input.svelte';
	import Select from '$components/ui/Select.svelte';
	import ConnectionTimeline from '$components/activity/ConnectionTimeline.svelte';
	import MetricChart from '$components/activity/MetricChart.svelte';
	import AuditLogView from '$components/audit/AuditLogView.svelte';
	import { formatDuration } from '$utils/format';
	import type { ConnEvent } from '$utils/connections';

	interface MetricSample {
		at: string;
		cpu_pct: number;
		mem_pct: number;
		disk_pct: number;
		net_rx_bps?: number;
		net_tx_bps?: number;
		battery_pct?: number;
		temp_c?: number;
	}

	interface HistorySummary {
		sample_count: number;
		cpu_avg: number;
		cpu_max: number;
		cpu_min: number;
		mem_avg: number;
		mem_max: number;
		mem_min: number;
		disk_avg: number;
		disk_max: number;
		net_rx_peak: number;
		net_tx_peak: number;
		net_rx_avg: number;
		net_tx_avg: number;
		temp_avg: number;
		temp_max: number;
		batt_min: number;
		batt_max: number;
		connect_count: number;
		disconnect_count: number;
		total_online_s: number;
		total_offline_s: number;
		longest_online_s: number;
		longest_offline_s: number;
	}

	interface DeviceHistory {
		connections?: (ConnEvent & { device?: number; version: string; ip: string })[];
		metrics?: MetricSample[];
		summary?: HistorySummary;
	}

	interface Props {
		deviceId: number;
		mode: 'metrics' | 'audit';
	}

	let { deviceId, mode }: Props = $props();
	let history = $state<DeviceHistory | null>(null);
	let range = $state<'15m' | '1h' | '6h' | '24h' | '7d' | '30d' | 'all'>('24h');
	let customMode = $state(false);
	let fromTime = $state(toLocalInput(Date.now() - 24 * 3600_000));
	let toTime = $state(toLocalInput(Date.now()));
	let sampleFilter = $state('');
	let connFilter = $state('');
	let connEventType = $state('');
	const device = $derived(inventory.devices.find((d) => d.ID === deviceId) ?? null);

	const rangeMsMap: Record<string, number> = {
		'15m': 15 * 60_000,
		'1h': 3600_000,
		'6h': 6 * 3600_000,
		'24h': 24 * 3600_000,
		'7d': 7 * 24 * 3600_000,
		'30d': 30 * 24 * 3600_000
	};

	function toLocalInput(ms: number): string {
		return new Date(ms).toISOString().slice(0, 16);
	}

	function syncInputsForRange(r: typeof range) {
		const dur = rangeMsMap[r];
		if (!dur) {
			fromTime = '';
			toTime = '';
			return;
		}
		const now = Date.now();
		fromTime = toLocalInput(now - dur);
		toTime = toLocalInput(now);
	}

	async function load() {
		if (mode !== 'metrics' || !deviceId) return;
		const qs = new URLSearchParams();
		if (customMode && fromTime.trim()) {
			qs.set('from', fromTime.trim());
			if (toTime.trim()) qs.set('to', toTime.trim());
		} else {
			qs.set('range', range);
		}
		qs.set('limit', '2000');
		history = await api.get<DeviceHistory>(`/devices/${deviceId}/history?${qs.toString()}`);
	}

	function stepWindow(dir: -1 | 1) {
		const dur = rangeMsMap[range] ?? 24 * 3600_000;
		const curFrom = fromTime ? Date.parse(fromTime + ':00Z') : Date.now() - dur;
		const curTo = toTime ? Date.parse(toTime + ':00Z') : Date.now();
		const span = Math.max(15 * 60_000, curTo - curFrom);
		let nextFrom = curFrom + dir * span;
		let nextTo = curTo + dir * span;
		const now = Date.now();
		if (nextTo > now) {
			nextTo = now;
			nextFrom = now - span;
		}
		fromTime = toLocalInput(nextFrom);
		toTime = toLocalInput(nextTo);
		customMode = true;
		void load();
	}

	$effect(() => {
		void inventory.version;
		void range;
		if (deviceId && mode === 'metrics') void load();
	});

	const chrono = $derived([...(history?.metrics ?? [])].reverse());
	const sum = $derived(history?.summary ?? null);

	const cpuPoints = $derived(chrono.map((m) => ({ at: m.at, v: m.cpu_pct ?? 0 })));
	const memPoints = $derived(chrono.map((m) => ({ at: m.at, v: m.mem_pct ?? 0 })));
	const diskPoints = $derived(chrono.map((m) => ({ at: m.at, v: m.disk_pct ?? 0 })));
	const netPoints = $derived(chrono.map((m) => ({ at: m.at, v: m.net_rx_bps ?? 0, v2: m.net_tx_bps ?? 0 })));
	const tempPoints = $derived(chrono.map((m) => ({ at: m.at, v: m.temp_c ?? 0 })));
	const battPoints = $derived(chrono.map((m) => ({ at: m.at, v: m.battery_pct ?? 0 })));

	const hasTemp = $derived(chrono.some((m) => (m.temp_c ?? 0) > 0));
	const hasBattery = $derived(chrono.some((m) => (m.battery_pct ?? -1) >= 0));

	const availabilityPct = $derived.by(() => {
		if (!sum) return null;
		const tot = sum.total_online_s + sum.total_offline_s;
		if (tot <= 0) return null;
		return (sum.total_online_s / tot) * 100;
	});

	const filteredSamples = $derived.by(() => {
		const list = history?.metrics ?? [];
		const q = sampleFilter.trim().toLowerCase();
		const res = q ? list.filter((m) => m.at.toLowerCase().includes(q)) : list;
		return res.slice(0, 300);
	});

	const filteredConns = $derived.by(() => {
		const list = history?.connections ?? [];
		const q = connFilter.trim().toLowerCase();
		return list.filter((c) => {
			if (connEventType && c.event !== connEventType) return false;
			if (!q) return true;
			return (
				c.at.toLowerCase().includes(q) ||
				(c.ip || '').toLowerCase().includes(q) ||
				(c.version || '').toLowerCase().includes(q) ||
				(c.event || '').toLowerCase().includes(q)
			);
		});
	});

	function formatRate(bps: number): string {
		if (bps >= 1024 * 1024) return `${(bps / (1024 * 1024)).toFixed(1)} MB/s`;
		if (bps >= 1024) return `${(bps / 1024).toFixed(0)} KB/s`;
		return `${Math.round(bps)} B/s`;
	}

	function selectRange(r: typeof range) {
		range = r;
		customMode = false;
		syncInputsForRange(r);
		void load();
	}

	function applyCustomRange() {
		customMode = Boolean(fromTime.trim());
		void load();
	}

	async function exportSamplesCSV() {
		const rows = ['time_utc,cpu_pct,mem_pct,disk_pct,net_rx_bps,net_tx_bps,battery_pct,temp_c'];
		for (const m of history?.metrics ?? []) {
			rows.push(`${m.at},${m.cpu_pct},${m.mem_pct},${m.disk_pct},${m.net_rx_bps ?? 0},${m.net_tx_bps ?? 0},${m.battery_pct ?? -1},${m.temp_c ?? 0}`);
		}
		await saveWithDialog(new Blob([rows.join('\n')], { type: 'text/csv' }), `metrics-device-${deviceId}.csv`);
	}

	async function exportConnsCSV() {
		const rows = ['time_utc,event,duration_s,ip,version'];
		for (const c of filteredConns) {
			rows.push(`${c.at},${c.event},${c.duration_s ?? 0},${c.ip ?? ''},${c.version ?? ''}`);
		}
		await saveWithDialog(new Blob([rows.join('\n')], { type: 'text/csv' }), `connections-device-${deviceId}.csv`);
	}
</script>

{#if mode === 'audit'}
	<AuditLogView {deviceId} />
{:else}
	<div class="space-y-4">
		<div class="flex flex-wrap items-center justify-between gap-2">
			<div class="flex flex-wrap items-center gap-1.5">
				<h2 class="text-sm font-semibold mr-2">Metrics & History</h2>
				{#each ['15m', '1h', '6h', '24h', '7d', '30d', 'all'] as r}
					<Button
						size="sm"
						variant={!customMode && range === r ? 'default' : 'ghost'}
						onclick={() => selectRange(r as typeof range)}
					>
						{r.toUpperCase()}
					</Button>
				{/each}
			</div>
			<div class="flex flex-wrap items-center gap-1.5">
				<Button size="sm" variant="ghost" onclick={() => stepWindow(-1)} title="Step back">
					<ChevronLeft class="h-3.5 w-3.5" />
				</Button>
				<input
					type="datetime-local"
					bind:value={fromTime}
					onchange={applyCustomRange}
					class="h-7 rounded border border-border bg-surface px-2 text-[11px] text-foreground"
					title="From (UTC)"
				/>
				<span class="text-[11px] text-muted-foreground">to</span>
				<input
					type="datetime-local"
					bind:value={toTime}
					onchange={applyCustomRange}
					class="h-7 rounded border border-border bg-surface px-2 text-[11px] text-foreground"
					title="To (UTC)"
				/>
				<Button size="sm" variant="ghost" onclick={() => stepWindow(1)} title="Step forward">
					<ChevronRight class="h-3.5 w-3.5" />
				</Button>
				<Button size="sm" variant="secondary" onclick={applyCustomRange}>Apply</Button>
				<Button size="sm" variant="ghost" onclick={load}><RefreshCw class="h-3.5 w-3.5" /></Button>
			</div>
		</div>

		{#if sum}
			<div class="grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-5 gap-2 text-xs tabular-nums">
				<div class="rounded-md border border-border bg-surface px-3 py-2">
					<div class="text-[11px] text-muted-foreground">CPU Avg / Peak</div>
					<div class="font-semibold text-foreground">{sum.cpu_avg.toFixed(1)}% / {sum.cpu_max.toFixed(1)}%</div>
					<div class="text-[10px] text-muted-foreground">Min {sum.cpu_min.toFixed(1)}%</div>
				</div>
				<div class="rounded-md border border-border bg-surface px-3 py-2">
					<div class="text-[11px] text-muted-foreground">RAM Avg / Peak</div>
					<div class="font-semibold text-foreground">{sum.mem_avg.toFixed(1)}% / {sum.mem_max.toFixed(1)}%</div>
					<div class="text-[10px] text-muted-foreground">Min {sum.mem_min.toFixed(1)}%</div>
				</div>
				<div class="rounded-md border border-border bg-surface px-3 py-2">
					<div class="text-[11px] text-muted-foreground">Disk Avg / Peak</div>
					<div class="font-semibold text-foreground">{sum.disk_avg.toFixed(1)}% / {sum.disk_max.toFixed(1)}%</div>
					<div class="text-[10px] text-muted-foreground">{sum.sample_count} samples</div>
				</div>
				<div class="rounded-md border border-border bg-surface px-3 py-2">
					<div class="text-[11px] text-muted-foreground">Net Peak RX / TX</div>
					<div class="font-semibold text-foreground truncate">{formatRate(sum.net_rx_peak)} / {formatRate(sum.net_tx_peak)}</div>
					<div class="text-[10px] text-muted-foreground truncate">Avg {formatRate(sum.net_rx_avg)} / {formatRate(sum.net_tx_avg)}</div>
				</div>
				<div class="rounded-md border border-border bg-surface px-3 py-2">
					<div class="text-[11px] text-muted-foreground">Availability</div>
					<div class="font-semibold text-foreground">{availabilityPct !== null ? `${availabilityPct.toFixed(1)}%` : '-'}</div>
					<div class="text-[10px] text-muted-foreground">{sum.connect_count} connects · {sum.disconnect_count} drops</div>
				</div>
			</div>
		{/if}

		<div class="text-[11px] text-muted-foreground">
			Scroll on any chart to zoom, drag to pan, and hover to compare all charts at the same timestamp.
		</div>

		<div class="grid grid-cols-1 lg:grid-cols-2 gap-3">
			<MetricChart
				title="CPU Usage"
				label1="CPU"
				points={cpuPoints}
				color="#3b82f6"
				maxY={100}
				subtitle={sum ? `Avg ${sum.cpu_avg.toFixed(1)}% · Peak ${sum.cpu_max.toFixed(1)}%` : ''}
			/>
			<MetricChart
				title="Memory Usage"
				label1="RAM"
				points={memPoints}
				color="#a855f7"
				maxY={100}
				subtitle={sum ? `Avg ${sum.mem_avg.toFixed(1)}% · Peak ${sum.mem_max.toFixed(1)}%` : ''}
			/>
			<MetricChart
				title="Disk Usage"
				label1="Disk"
				points={diskPoints}
				color="#f59e0b"
				maxY={100}
				subtitle={sum ? `Avg ${sum.disk_avg.toFixed(1)}% · Peak ${sum.disk_max.toFixed(1)}%` : ''}
			/>
			<MetricChart
				title="Network Throughput"
				points={netPoints}
				color="#10b981"
				color2="#06b6d4"
				label1="RX"
				label2="TX"
				formatValue={formatRate}
				subtitle={sum ? `Peak ${formatRate(sum.net_rx_peak)} / ${formatRate(sum.net_tx_peak)}` : ''}
			/>
			{#if hasTemp}
				<MetricChart
					title="Temperature"
					label1="Temp"
					points={tempPoints}
					color="#ef4444"
					formatValue={(v) => `${v.toFixed(1)}°C`}
					subtitle={sum ? `Avg ${sum.temp_avg.toFixed(1)}°C · Peak ${sum.temp_max.toFixed(1)}°C` : ''}
				/>
			{/if}
			{#if hasBattery}
				<MetricChart
					title="Battery Level"
					label1="Battery"
					points={battPoints}
					color="#22c55e"
					maxY={100}
					formatValue={(v) => `${v.toFixed(0)}%`}
					subtitle={sum && sum.batt_min >= 0 ? `Min ${sum.batt_min}% · Max ${sum.batt_max}%` : ''}
				/>
			{/if}
		</div>

		<ConnectionTimeline events={history?.connections ?? []} online={device?.Online ?? false} lastSeen={device?.LastSeen ?? ''} />

		<div class="grid grid-cols-1 xl:grid-cols-2 gap-4">
			<div class="rounded-md border border-border bg-surface overflow-hidden">
				<div class="px-3 py-2 border-b border-border flex flex-wrap items-center justify-between gap-2">
					<span class="text-xs font-semibold">Metric Samples ({history?.metrics?.length ?? 0})</span>
					<div class="flex items-center gap-1.5">
						<div class="relative w-40">
							<Search class="h-3 w-3 text-muted-foreground absolute left-2 top-1/2 -translate-y-1/2" />
							<Input bind:value={sampleFilter} placeholder="Filter time..." class="h-6 pl-6 text-[11px]" />
						</div>
						<Button size="sm" variant="ghost" onclick={exportSamplesCSV} title="Export CSV">
							<Download class="h-3.5 w-3.5" />
						</Button>
					</div>
				</div>
				<div class="max-h-80 overflow-auto">
					<table class="w-full text-xs tabular-nums">
						<thead class="bg-surface-alt text-muted-foreground sticky top-0">
							<tr>
								<th class="text-left px-2.5 py-1.5">Time (UTC)</th>
								<th class="text-right px-2 py-1.5">CPU</th>
								<th class="text-right px-2 py-1.5">RAM</th>
								<th class="text-right px-2 py-1.5">Disk</th>
								<th class="text-right px-2 py-1.5">Net RX/TX</th>
								{#if hasTemp}<th class="text-right px-2 py-1.5">Temp</th>{/if}
								{#if hasBattery}<th class="text-right px-2 py-1.5">Batt</th>{/if}
							</tr>
						</thead>
						<tbody class="divide-y divide-border/50">
							{#each filteredSamples as m}
								<tr class="hover:bg-surface-alt/40">
									<td class="px-2.5 py-1 text-muted-foreground whitespace-nowrap font-mono text-[11px]">{m.at}</td>
									<td class="px-2 py-1 text-right">{(m.cpu_pct ?? 0).toFixed(1)}%</td>
									<td class="px-2 py-1 text-right">{(m.mem_pct ?? 0).toFixed(1)}%</td>
									<td class="px-2 py-1 text-right">{(m.disk_pct ?? 0).toFixed(1)}%</td>
									<td class="px-2 py-1 text-right text-[11px] text-muted-foreground whitespace-nowrap">
										{formatRate(m.net_rx_bps ?? 0)} / {formatRate(m.net_tx_bps ?? 0)}
									</td>
									{#if hasTemp}<td class="px-2 py-1 text-right">{(m.temp_c ?? 0) > 0 ? `${(m.temp_c ?? 0).toFixed(0)}°C` : '-'}</td>{/if}
									{#if hasBattery}<td class="px-2 py-1 text-right">{(m.battery_pct ?? -1) >= 0 ? `${m.battery_pct}%` : '-'}</td>{/if}
								</tr>
							{:else}
								<tr><td colspan={5 + (hasTemp ? 1 : 0) + (hasBattery ? 1 : 0)} class="px-3 py-6 text-center text-muted-foreground">No matching metric samples.</td></tr>
							{/each}
						</tbody>
					</table>
				</div>
			</div>

			<div class="rounded-md border border-border bg-surface overflow-hidden">
				<div class="px-3 py-2 border-b border-border flex flex-wrap items-center justify-between gap-2">
					<span class="text-xs font-semibold">Connection Events ({filteredConns.length})</span>
					<div class="flex items-center gap-1.5">
						<div class="relative w-36">
							<Search class="h-3 w-3 text-muted-foreground absolute left-2 top-1/2 -translate-y-1/2" />
							<Input bind:value={connFilter} placeholder="IP, ver, time..." class="h-6 pl-6 text-[11px]" />
						</div>
						<Select bind:value={connEventType} class="h-6 w-28 text-[11px]">
							<option value="">All events</option>
							<option value="connected">connected</option>
							<option value="disconnected">disconnected</option>
							<option value="decommissioned">decommissioned</option>
						</Select>
						<Button size="sm" variant="ghost" onclick={exportConnsCSV} title="Export CSV">
							<Download class="h-3.5 w-3.5" />
						</Button>
					</div>
				</div>
				<div class="max-h-80 overflow-auto">
					<table class="w-full text-xs">
						<thead class="bg-surface-alt text-muted-foreground sticky top-0">
							<tr><th class="text-left px-3 py-1.5">Time (UTC)</th><th class="text-left px-3 py-1.5">Event</th><th class="text-left px-3 py-1.5">Duration</th><th class="text-left px-3 py-1.5">IP</th><th class="text-left px-3 py-1.5">Ver</th></tr>
						</thead>
						<tbody class="divide-y divide-border/50">
							{#each filteredConns as c (c.id)}
								<tr class="hover:bg-surface-alt/40">
									<td class="px-3 py-1.5 text-muted-foreground whitespace-nowrap font-mono text-[11px]">{c.at}</td>
									<td class="px-3 py-1.5"><Badge variant={c.event === 'connected' ? 'success' : 'muted'}>{c.event}</Badge></td>
									<td class="px-3 py-1.5 text-muted-foreground whitespace-nowrap">{c.duration_s ? formatDuration(c.duration_s) : '-'}</td>
									<td class="px-3 py-1.5 font-mono text-[11px]">{c.ip}</td>
									<td class="px-3 py-1.5 text-muted-foreground">{c.version}</td>
								</tr>
							{:else}
								<tr><td colspan="5" class="px-3 py-6 text-center text-muted-foreground">No connection events recorded.</td></tr>
							{/each}
						</tbody>
					</table>
				</div>
			</div>
		</div>
	</div>
{/if}
