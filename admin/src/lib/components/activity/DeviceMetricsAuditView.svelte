<script lang="ts">
	import { RefreshCw } from 'lucide-svelte';
	import { api } from '$api/client';
	import { inventory } from '$stores/inventory.svelte';
	import Button from '$components/ui/Button.svelte';
	import Badge from '$components/ui/Badge.svelte';
	import ConnectionTimeline from '$components/activity/ConnectionTimeline.svelte';
	import AuditLogView from '$components/audit/AuditLogView.svelte';
	import { formatDuration } from '$utils/format';
	import type { ConnEvent } from '$utils/connections';

	interface DeviceHistory {
		connections?: (ConnEvent & { device?: number; version: string; ip: string })[];
		metrics?: { at: string; cpu_pct: number; mem_pct: number; disk_pct: number }[];
	}

	interface Props {
		deviceId: number;
		mode: 'metrics' | 'audit';
	}

	let { deviceId, mode }: Props = $props();
	let history = $state<DeviceHistory | null>(null);
	const device = $derived(inventory.devices.find((d) => d.ID === deviceId) ?? null);

	async function load() {
		if (mode === 'metrics') history = await api.get<DeviceHistory>(`/devices/${deviceId}/history`);
	}

	$effect(() => {
		void inventory.version;
		if (deviceId && mode === 'metrics') void load();
	});
</script>

{#if mode === 'audit'}
	<AuditLogView {deviceId} />
{:else}
	<div class="space-y-4">
		<div class="flex items-center justify-between">
			<h2 class="text-sm font-semibold">Metrics & Connection History</h2>
			<Button size="sm" variant="ghost" onclick={load}><RefreshCw class="h-3.5 w-3.5" /> Refresh</Button>
		</div>

		<ConnectionTimeline events={history?.connections ?? []} online={device?.Online ?? false} lastSeen={device?.LastSeen ?? ''} />

		<div class="grid grid-cols-1 lg:grid-cols-2 gap-4">
			<div class="rounded-md border border-border bg-surface overflow-hidden">
				<div class="px-3 py-2 border-b border-border text-xs font-semibold">Recent Metric Samples</div>
				<table class="w-full text-xs">
					<thead class="bg-surface-alt text-muted-foreground">
						<tr><th class="text-left px-3 py-1.5">Time</th><th class="text-right px-3 py-1.5">CPU</th><th class="text-right px-3 py-1.5">RAM</th><th class="text-right px-3 py-1.5">Disk</th></tr>
					</thead>
					<tbody class="divide-y divide-border/50">
						{#each history?.metrics ?? [] as m}
							<tr>
								<td class="px-3 py-1.5 text-muted-foreground">{m.at}</td>
								<td class="px-3 py-1.5 text-right">{(m.cpu_pct ?? 0).toFixed(1)}%</td>
								<td class="px-3 py-1.5 text-right">{(m.mem_pct ?? 0).toFixed(1)}%</td>
								<td class="px-3 py-1.5 text-right">{(m.disk_pct ?? 0).toFixed(1)}%</td>
							</tr>
						{:else}
							<tr><td colspan="4" class="px-3 py-6 text-center text-muted-foreground">No metric samples yet.</td></tr>
						{/each}
					</tbody>
				</table>
			</div>

			<div class="rounded-md border border-border bg-surface overflow-hidden">
				<div class="px-3 py-2 border-b border-border text-xs font-semibold">Connection Events</div>
				<table class="w-full text-xs">
					<thead class="bg-surface-alt text-muted-foreground">
						<tr><th class="text-left px-3 py-1.5">Time (UTC)</th><th class="text-left px-3 py-1.5">Event</th><th class="text-left px-3 py-1.5">Duration</th><th class="text-left px-3 py-1.5">IP</th><th class="text-left px-3 py-1.5">Ver</th></tr>
					</thead>
					<tbody class="divide-y divide-border/50">
						{#each history?.connections ?? [] as c (c.id)}
							<tr>
								<td class="px-3 py-1.5 text-muted-foreground whitespace-nowrap">{c.at}</td>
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
{/if}
