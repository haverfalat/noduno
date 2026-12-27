<script lang="ts">
	import { ArrowLeft, History, RefreshCw, Search } from 'lucide-svelte';
	import { activityApi } from '$api/endpoints';
	import { inventory } from '$stores/inventory.svelte';
	import type { ActivityLogGroup, AppActivityEntry } from '$api/types';
	import Button from '$components/ui/Button.svelte';
	import Input from '$components/ui/Input.svelte';
	import TimelineModal from './TimelineModal.svelte';
	import { formatDuration } from '$utils/format';

	interface Props {
		deviceId: number;
	}

	let { deviceId }: Props = $props();
	let dates = $state<ActivityLogGroup[]>([]);
	let activeDate = $state('');
	let entries = $state<AppActivityEntry[]>([]);
	let sortKey = $state<'started_at' | 'app_name' | 'duration_s' | 'username'>('started_at');
	let sortDesc = $state(true);
	let query = $state('');
	let timelineOpen = $state(false);
	let timelineAt = $state('');

	async function loadDates() {
		dates = (await activityApi.appDates(deviceId)) ?? [];
	}

	async function openDate(date: string) {
		activeDate = date;
		entries = (await activityApi.appsByDate(deviceId, date)) ?? [];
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
			sortDesc = k === 'started_at' || k === 'duration_s';
		}
	}

	const sorted = $derived.by(() => {
		const q = query.trim().toLowerCase();
		const filtered = q
			? entries.filter(
					(e) =>
						e.app_name.toLowerCase().includes(q) ||
						e.window_title.toLowerCase().includes(q) ||
						(e.username || '').toLowerCase().includes(q) ||
						e.started_at.toLowerCase().includes(q)
				)
			: entries;
		return [...filtered].sort((a, b) => {
			const av = a[sortKey];
			const bv = b[sortKey];
			const cmp = typeof av === 'number' && typeof bv === 'number' ? av - bv : String(av).localeCompare(String(bv));
			return sortDesc ? -cmp : cmp;
		});
	});
	const totalDuration = $derived(sorted.reduce((acc, e) => acc + (e.duration_s || 0), 0));
</script>

<div class="space-y-3">
	<div class="flex items-center justify-between">
		<div class="flex items-center gap-2">
			{#if activeDate}
				<Button size="sm" variant="ghost" onclick={() => (activeDate = '')}><ArrowLeft class="h-3.5 w-3.5" /> Back</Button>
				<h2 class="text-sm font-semibold">Applications: {activeDate}</h2>
			{:else}
				<h2 class="text-sm font-semibold">Applications</h2>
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
					<tr><th class="text-left px-3 py-2 font-medium">Date</th><th class="text-left px-3 py-2 font-medium">Records</th></tr>
				</thead>
				<tbody class="divide-y divide-border/50">
					{#each dates as g}
						<tr ondblclick={() => openDate(g.date)} onclick={() => openDate(g.date)} class="cursor-pointer hover:bg-surface-alt/50">
							<td class="px-3 py-2 font-medium text-foreground">{g.date}</td>
							<td class="px-3 py-2 text-muted-foreground">{g.count}</td>
						</tr>
					{:else}
						<tr><td colspan="2" class="px-3 py-8 text-center text-muted-foreground">No application activity recorded yet.</td></tr>
					{/each}
				</tbody>
			</table>
		</div>
	{:else}
		<div class="flex flex-wrap items-center justify-between gap-2">
			<div class="relative w-64">
				<Search class="h-3.5 w-3.5 text-muted-foreground absolute left-2.5 top-1/2 -translate-y-1/2" />
				<Input bind:value={query} placeholder="Search app, title, user, or time..." class="h-7 pl-8 text-xs" />
			</div>
			<div class="text-xs text-muted-foreground tabular-nums">
				{sorted.length} records · total {formatDuration(totalDuration)}
			</div>
		</div>
		<div class="rounded-md border border-border bg-surface overflow-hidden">
			<table class="w-full text-xs">
				<thead class="bg-surface-alt text-muted-foreground border-b border-border">
					<tr>
						<th class="text-left px-3 py-2 font-medium cursor-pointer" onclick={() => toggleSort('started_at')}>Time (UTC)</th>
						<th class="text-left px-3 py-2 font-medium cursor-pointer" onclick={() => toggleSort('app_name')}>Application</th>
						<th class="text-left px-3 py-2 font-medium">Window Title</th>
						<th class="text-left px-3 py-2 font-medium cursor-pointer" onclick={() => toggleSort('duration_s')}>Duration</th>
						<th class="text-left px-3 py-2 font-medium cursor-pointer" onclick={() => toggleSort('username')}>User</th>
						<th class="text-right px-3 py-2 font-medium">Timeline</th>
					</tr>
				</thead>
				<tbody class="divide-y divide-border/50">
					{#each sorted as e (e.id)}
						<tr class="hover:bg-surface-alt/40">
							<td class="px-3 py-1.5 whitespace-nowrap text-muted-foreground">{e.started_at}</td>
							<td class="px-3 py-1.5 font-medium text-foreground">{e.app_name}</td>
							<td class="px-3 py-1.5 max-w-md truncate text-foreground" title={e.window_title}>{e.window_title}</td>
							<td class="px-3 py-1.5 whitespace-nowrap">{formatDuration(e.duration_s)}</td>
							<td class="px-3 py-1.5 text-muted-foreground">{e.username || '-'}</td>
							<td class="px-3 py-1.5 text-right">
								<Button size="sm" variant="ghost" onclick={() => { timelineAt = e.started_at; timelineOpen = true; }}>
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
