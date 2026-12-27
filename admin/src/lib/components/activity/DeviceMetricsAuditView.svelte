<script lang="ts">
	import { RefreshCw, Search } from 'lucide-svelte';
	import { api } from '$api/client';
	import { inventory } from '$stores/inventory.svelte';
	import Button from '$components/ui/Button.svelte';
	import Badge from '$components/ui/Badge.svelte';
	import Input from '$components/ui/Input.svelte';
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

	interface DeviceHistory {
		connections?: (ConnEvent & { device?: number; version: string; ip: string })[];
		metrics?: MetricSample[];
	}

	interface Props {
		deviceId: number;
		mode: 'metrics' | 'audit';
	}

	let { deviceId, mode }: Props = $props();
	let history = $state<DeviceHistory | null>(null);
	let range = $state<'15m' | '1h' | '6h' | '24h' | '7d' | '30d' | 'all'>('24h');
	let fromTime = $state('');
	let toTime = $state('');
	let sampleFilter = $state('');
	let hoverIndex = $state<number | null>(null);
	const device = $derived(inventory.devices.find((d) => d.ID === deviceId) ?? null);

	async function load() {
		if (mode !== 'metrics' || !deviceId) return;
		const qs = new URLSearchParams();
		if (fromTime.trim()) qs.set('from', fromTime.trim());
		else qs.set('range', range);
		if (toTime.trim()) qs.set('to', toTime.trim());
		qs.set('limit', '1000');
		history = await api.get<DeviceHistory>(`/devices/${deviceId}/history?${qs.toString()}`);
	}

	$effect(() => {
		void inventory.version;
		void range;
		if (deviceId && mode === 'metrics') void load();
	});

	// Chronological order (oldest -> newest) for charts
	const chrono = $derived([...(history?.metrics ?? [])].reverse());

	const cpuPoints = $derived(chrono.map((m) => ({ at: m.at, v: m.cpu_pct ?? 0 })));
	const memPoints = $derived(chrono.map((m) => ({ at: m.at, v: m.mem_pct ?? 0 })));
	const diskPoints = $derived(chrono.map((m) => ({ at: m.at, v: m.disk_pct ?? 0 })));
	const netPoints = $derived(
		chrono.map((m) => ({ at: m.at, v: m.net_rx_bps ?? 0, v2: m.net_tx_bps ?? 0 }))
	);
	const tempPoints = $derived(chrono.map((m) => ({ at: m.at, v: m.temp_c ?? 0 })));
	const battPoints = $derived(chrono.map((m) => ({ at: m.at, v: m.battery_pct ?? 0 })));

	const hasTemp = $derived(chrono.some((m) => (m.temp_c ?? 0) > 0));
	const hasBattery = $derived(chrono.some((m) => (m.battery_pct ?? 0) > 0));

	const filteredSamples = $derived.by(() => {
		const list = history?.metrics ?? [];
		const q = sampleFilter.trim().toLowerCase();
		if (!q) return list.slice(0, 150);
		return list.filter((m) => m.at.toLowerCase().includes(q)).slice(0, 150);
	});

	function formatRate(bps: number): string {
		if (bps >= 1024 * 1024) return `${(bps / (1024 * 1024)).toFixed(1)} MB/s`;
		if (bps >= 1024) return `${(bps / 1024).toFixed(0)} KB/s`;
		return `${Math.round(bps)} B/s`;
	}

	function selectRange(r: typeof range) {
		range = r;
		fromTime = '';
		toTime = '';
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
						variant={!fromTime && range === r ? 'default' : 'ghost'}
						onclick={() => selectRange(r as typeof range)}
					>
						{r.toUpperCase()}
					</Button>
				{/each}
			</div>
			<div class="flex flex-wrap items-center gap-1.5">
				<input
					type="datetime-local"
					bind:value={fromTime}
					class="h-7 rounded border border-border bg-surface px-2 text-[11px] text-foreground"
					title="From (UTC)"
				/>
				<span class="text-[11px] text-muted-foreground">to</span>
				<input
					type="datetime-local"
					bind:value={toTime}
					class="h-7 rounded border border-border bg-surface px-2 text-[11px] text-foreground"
					title="To (UTC)"
				/>
				<Button size="sm" variant="secondary" onclick={load}>Apply</Button>
				<Button size="sm" variant="ghost" onclick={load}><RefreshCw class="h-3.5 w-3.5" /></Button>
			</div>
		</div>

		{#if device?.Report?.Metrics}
			{@const lm = device.Report.Metrics}
			<div class="grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-6 gap-2 text-xs tabular-nums">
				<div class="rounded-md border border-border bg-surface px-3 py-2">
					<div class="text-[11px] text-muted-foreground">CPU Now</div>
					<div class="font-semibold text-foreground">{(lm.cpu_pct ?? 0).toFixed(1)}%</div>
				</div>
				<div class="rounded-md border border-border bg-surface px-3 py-2">
					<div class="text-[11px] text-muted-foreground">Memory Now</div>
					<div class="font-semibold text-foreground">{(lm.mem_pct ?? 0).toFixed(1)}%</div>
				</div>
				<div class="rounded-md border border-border bg-surface px-3 py-2">
					<div class="text-[11px] text-muted-foreground">Disk Now</div>
					<div class="font-semibold text-foreground">{(lm.disk_pct ?? 0).toFixed(1)}%</div>
				</div>
				<div class="rounded-md border border-border bg-surface px-3 py-2">
					<div class="text-[11px] text-muted-foreground">Network RX / TX</div>
					<div class="font-semibold text-foreground truncate">{formatRate(lm.net_rx_bps ?? 0)} / {formatRate(lm.net_tx_bps ?? 0)}</div>
				</div>
				<div class="rounded-md border border-border bg-surface px-3 py-2">
					<div class="text-[11px] text-muted-foreground">Uptime</div>
					<div class="font-semibold text-foreground">{lm.uptime_sec ? formatDuration(lm.uptime_sec) : '-'}</div>
				</div>
				<div class="rounded-md border border-border bg-surface px-3 py-2">
					<div class="text-[11px] text-muted-foreground">Samples Shown</div>
					<div class="font-semibold text-foreground">{chrono.length}</div>
				</div>
			</div>
		{/if}

		<div class="grid grid-cols-1 lg:grid-cols-2 gap-3">
			<MetricChart title="CPU Usage" points={cpuPoints} color="#3b82f6" maxY={100} bind:hoverIndex />
			<MetricChart title="Memory Usage" points={memPoints} color="#a855f7" maxY={100} bind:hoverIndex />
			<MetricChart title="Disk Usage" points={diskPoints} color="#f59e0b" maxY={100} bind:hoverIndex />
			<MetricChart
				title="Network Throughput"
				points={netPoints}
				color="#10b981"
				color2="#06b6d4"
				label1="RX"
				label2="TX"
				formatValue={formatRate}
				bind:hoverIndex
			/>
			{#if hasTemp}
				<MetricChart
					title="Temperature"
					points={tempPoints}
					color="#ef4444"
					formatValue={(v) => `${v.toFixed(1)}°C`}
					bind:hoverIndex
				/>
			{/if}
			{#if hasBattery}
				<MetricChart
					title="Battery Level"
					points={battPoints}
					color="#22c55e"
					maxY={100}
					formatValue={(v) => `${v.toFixed(0)}%`}
					bind:hoverIndex
				/>
			{/if}
		</div>

		<ConnectionTimeline events={history?.connections ?? []} online={device?.Online ?? false} lastSeen={device?.LastSeen ?? ''} />

		<div class="grid grid-cols-1 lg:grid-cols-2 gap-4">
			<div class="rounded-md border border-border bg-surface overflow-hidden">
				<div class="px-3 py-2 border-b border-border flex items-center justify-between gap-2">
					<span class="text-xs font-semibold">Metric Samples (UTC)</span>
					<div class="relative w-44">
						<Search class="h-3 w-3 text-muted-foreground absolute left-2 top-1/2 -translate-y-1/2" />
						<Input bind:value={sampleFilter} placeholder="Filter time (e.g. 14:20)..." class="h-6 pl-6 text-[11px]" />
					</div>
				</div>
				<div class="max-h-72 overflow-auto">
					<table class="w-full text-xs tabular-nums">
						<thead class="bg-surface-alt text-muted-foreground sticky top-0">
							<tr>
								<th class="text-left px-2.5 py-1.5">Time (UTC)</th>
								<th class="text-right px-2 py-1.5">CPU</th>
								<th class="text-right px-2 py-1.5">RAM</th>
								<th class="text-right px-2 py-1.5">Disk</th>
								<th class="text-right px-2 py-1.5">Net RX/TX</th>
								{#if hasTemp}<th class="text-right px-2 py-1.5">Temp</th>{/if}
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
								</tr>
							{:else}
								<tr><td colspan={hasTemp ? 6 : 5} class="px-3 py-6 text-center text-muted-foreground">No matching metric samples.</td></tr>
							{/each}
						</tbody>
					</table>
				</div>
			</div>

			<div class="rounded-md border border-border bg-surface overflow-hidden">
				<div class="px-3 py-2 border-b border-border text-xs font-semibold">Connection Events</div>
				<div class="max-h-72 overflow-auto">
					<table class="w-full text-xs">
						<thead class="bg-surface-alt text-muted-foreground sticky top-0">
							<tr><th class="text-left px-3 py-1.5">Time (UTC)</th><th class="text-left px-3 py-1.5">Event</th><th class="text-left px-3 py-1.5">Duration</th><th class="text-left px-3 py-1.5">IP</th><th class="text-left px-3 py-1.5">Ver</th></tr>
						</thead>
						<tbody class="divide-y divide-border/50">
							{#each history?.connections ?? [] as c (c.id)}
								<tr>
									<td class="px-3 py-1.5 text-muted-foreground whitespace-nowrap font-mono text-[11px]">{c.at}</td>
									<td class="px-3 py-1.5"><Badge variant={c.event === 'connected' ? 'success' : 'muted'}>{c.event}</Badge></td>
									<td class="px-3 py-1.5 text-muted-foreground">{c.duration_s ? formatDuration(c.duration_s) : '-'}</td>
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
