<script lang="ts">
	import { ArrowLeft, History, RefreshCw, Search } from 'lucide-svelte';
	import { activityApi } from '$api/endpoints';
	import { inventory } from '$stores/inventory.svelte';
	import type { ActivityLogGroup, DiskActivityEntry } from '$api/types';
	import Button from '$components/ui/Button.svelte';
	import Badge from '$components/ui/Badge.svelte';
	import Input from '$components/ui/Input.svelte';
	import Select from '$components/ui/Select.svelte';
	import TimelineModal from './TimelineModal.svelte';

	interface Props {
		deviceId: number;
	}

	let { deviceId }: Props = $props();
	let dates = $state<ActivityLogGroup[]>([]);
	let activeDate = $state('');
	let entries = $state<DiskActivityEntry[]>([]);
	let sortKey = $state<'event_time' | 'event_type' | 'username' | 'path1'>('event_time');
	let sortDesc = $state(true);
	let query = $state('');
	let typeFilter = $state('');
	let timelineOpen = $state(false);
	let timelineAt = $state('');

	async function loadDates() {
		dates = (await activityApi.diskDates(deviceId)) ?? [];
	}

	async function openDate(date: string) {
		activeDate = date;
		entries = (await activityApi.diskByDate(deviceId, date)) ?? [];
	}

	$effect(() => {
		void inventory.version;
		if (!deviceId) return;
		if (activeDate) void openDate(activeDate);
		else void loadDates();
	});

	function toggleSort(k: typeof sortKey) {
		if (sortKey === k) sortDesc = !sortDesc;
		else {
			sortKey = k;
			sortDesc = k === 'event_time';
		}
	}

	const sorted = $derived.by(() => {
		const q = query.trim().toLowerCase();
		const filtered = entries.filter((e) => {
			if (typeFilter && e.event_type !== typeFilter) return false;
			if (!q) return true;
			return (
				e.path1.toLowerCase().includes(q) ||
				(e.path2 || '').toLowerCase().includes(q) ||
				(e.username || '').toLowerCase().includes(q) ||
				e.event_time.toLowerCase().includes(q)
			);
		});
		return [...filtered].sort((a, b) => {
			const cmp = String(a[sortKey]).localeCompare(String(b[sortKey]));
			return sortDesc ? -cmp : cmp;
		});
	});
</script>

<div class="space-y-3">
	<div class="flex items-center justify-between">
		<div class="flex items-center gap-2">
			{#if activeDate}
				<Button size="sm" variant="ghost" onclick={() => (activeDate = '')}><ArrowLeft class="h-3.5 w-3.5" /> Back</Button>
				<h2 class="text-sm font-semibold">Disk Activity: {activeDate}</h2>
			{:else}
				<h2 class="text-sm font-semibold">Disk Activity</h2>
			{/if}
		</div>
		<Button size="sm" variant="ghost" onclick={() => (activeDate ? openDate(activeDate) : loadDates())}>
			<RefreshCw class="h-3.5 w-3.5" /> Refresh
		</Button>
	</div>

	{#if !activeDate}
		<div class="rounded-md border border-border bg-surface overflow-hidden">
			<table class="w-full text-xs">
				<thead class="bg-surface-alt text-muted-foreground border-b border-border">
					<tr><th class="text-left px-3 py-2 font-medium">Date</th><th class="text-left px-3 py-2 font-medium">Events</th></tr>
				</thead>
				<tbody class="divide-y divide-border/50">
					{#each dates as g}
						<tr ondblclick={() => openDate(g.date)} onclick={() => openDate(g.date)} class="cursor-pointer hover:bg-surface-alt/50">
							<td class="px-3 py-2 font-medium text-foreground">{g.date}</td>
							<td class="px-3 py-2 text-muted-foreground">{g.count}</td>
						</tr>
					{:else}
						<tr><td colspan="2" class="px-3 py-8 text-center text-muted-foreground">No disk activity recorded yet.</td></tr>
					{/each}
				</tbody>
			</table>
		</div>
	{:else}
		<div class="flex flex-wrap items-center justify-between gap-2">
			<div class="flex items-center gap-2">
				<div class="relative w-64">
					<Search class="h-3.5 w-3.5 text-muted-foreground absolute left-2.5 top-1/2 -translate-y-1/2" />
					<Input bind:value={query} placeholder="Search path, user, or time..." class="h-7 pl-8 text-xs" />
				</div>
				<Select bind:value={typeFilter} class="h-7 w-32 text-xs">
					<option value="">All types</option>
					<option value="created">created</option>
					<option value="modified">modified</option>
					<option value="moved">moved</option>
					<option value="renamed">renamed</option>
					<option value="deleted">deleted</option>
				</Select>
			</div>
			<div class="text-xs text-muted-foreground tabular-nums">{sorted.length} events</div>
		</div>
		<div class="rounded-md border border-border bg-surface overflow-hidden">
			<table class="w-full text-xs">
				<thead class="bg-surface-alt text-muted-foreground border-b border-border">
					<tr>
						<th class="text-left px-3 py-2 font-medium cursor-pointer" onclick={() => toggleSort('event_time')}>Time (UTC)</th>
						<th class="text-left px-3 py-2 font-medium cursor-pointer" onclick={() => toggleSort('event_type')}>Event</th>
						<th class="text-left px-3 py-2 font-medium cursor-pointer" onclick={() => toggleSort('username')}>User</th>
						<th class="text-left px-3 py-2 font-medium cursor-pointer" onclick={() => toggleSort('path1')}>Path 1</th>
						<th class="text-left px-3 py-2 font-medium">Path 2</th>
						<th class="text-right px-3 py-2 font-medium">Timeline</th>
					</tr>
				</thead>
				<tbody class="divide-y divide-border/50">
					{#each sorted as e (e.id)}
						<tr class="hover:bg-surface-alt/40">
							<td class="px-3 py-1.5 whitespace-nowrap text-muted-foreground">{e.event_time}</td>
							<td class="px-3 py-1.5">
								<Badge variant={e.event_type === 'created' ? 'success' : e.event_type === 'deleted' ? 'destructive' : e.event_type === 'modified' ? 'default' : 'warning'}>
									{e.event_type}
								</Badge>
							</td>
							<td class="px-3 py-1.5 text-muted-foreground">{e.username || '-'}</td>
							<td class="px-3 py-1.5 max-w-sm truncate font-mono text-[11px]" title={e.path1}>{e.path1}</td>
							<td class="px-3 py-1.5 max-w-sm truncate font-mono text-[11px] text-muted-foreground" title={e.path2}>{e.path2 || '-'}</td>
							<td class="px-3 py-1.5 text-right">
								<Button size="sm" variant="ghost" onclick={() => { timelineAt = e.event_time; timelineOpen = true; }}>
									<History class="h-3.5 w-3.5" />
								</Button>
							</td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
	{/if}
</div>

<TimelineModal bind:open={timelineOpen} {deviceId} at={timelineAt} onclose={() => (timelineOpen = false)} />
