<script lang="ts">
	import {
		ArrowLeft,
		ChevronLeft,
		ChevronRight,
		Play,
		Pause,
		Download,
		Trash2,
		History,
		RefreshCw
	} from 'lucide-svelte';
	import { activityApi } from '$api/endpoints';
	import { confirmDialog } from '$stores/dialog.svelte';
	import { saveWithDialog } from '$utils/save';
	import type { ActivityLogGroup, ScreenshotEntry } from '$api/types';
	import Button from '$components/ui/Button.svelte';
	import TimelineModal from './TimelineModal.svelte';
	import { encodeBMP, formatBytes } from '$utils/format';

	interface Props {
		deviceId: number;
	}

	let { deviceId }: Props = $props();
	let dates = $state<ActivityLogGroup[]>([]);
	let activeDate = $state('');
	let entries = $state<ScreenshotEntry[]>([]);
	let sortKey = $state<'captured_at' | 'size_bytes'>('captured_at');
	let sortDesc = $state(true);
	let curIdx = $state(-1);
	let imgUrl = $state('');
	let status = $state('');
	let playing = $state(false);
	let timer: ReturnType<typeof setInterval> | null = null;
	let timelineOpen = $state(false);
	let timelineAt = $state('');

	const sorted = $derived(
		[...entries].sort((a, b) => {
			const cmp = sortKey === 'size_bytes' ? a.size_bytes - b.size_bytes : a.captured_at.localeCompare(b.captured_at);
			return sortDesc ? -cmp : cmp;
		})
	);

	async function loadDates() {
		dates = (await activityApi.screenshotDates(deviceId)) ?? [];
	}

	async function openDate(date: string) {
		stopPlay();
		activeDate = date;
		entries = (await activityApi.screenshotsByDate(deviceId, date)) ?? [];
		if (entries.length > 0) selectIndex(0);
		else {
			curIdx = -1;
			clearImg();
			status = 'No screenshots';
		}
	}

	function clearImg() {
		if (imgUrl) {
			URL.revokeObjectURL(imgUrl);
			imgUrl = '';
		}
	}

	async function selectIndex(idx: number) {
		if (idx < 0 || idx >= sorted.length) return;
		curIdx = idx;
		const e = sorted[idx];
		status = `Loading ${e.captured_at} (${idx + 1}/${sorted.length})...`;
		try {
			const blob = await activityApi.screenshotImage(deviceId, e.id);
			if (curIdx !== idx) return;
			clearImg();
			imgUrl = URL.createObjectURL(blob);
			status = `${e.captured_at}, ${formatBytes(e.size_bytes)}, ${idx + 1} / ${sorted.length}`;
		} catch (err) {
			status = err instanceof Error ? err.message : 'Failed to load screenshot';
		}
	}

	function step(delta: number) {
		if (sorted.length === 0) return;
		const next = (curIdx + delta + sorted.length) % sorted.length;
		selectIndex(next);
	}

	function stopPlay() {
		if (timer) {
			clearInterval(timer);
			timer = null;
		}
		playing = false;
	}

	function togglePlay() {
		if (playing) {
			stopPlay();
			return;
		}
		if (sorted.length === 0) return;
		playing = true;
		timer = setInterval(() => step(1), 800);
	}

	async function exportBMP() {
		if (!imgUrl || curIdx < 0 || !sorted[curIdx]) return;
		const img = new Image();
		img.src = imgUrl;
		await img.decode();
		const canvas = document.createElement('canvas');
		canvas.width = img.naturalWidth;
		canvas.height = img.naturalHeight;
		const ctx = canvas.getContext('2d');
		if (!ctx) return;
		ctx.drawImage(img, 0, 0);
		const bmpBlob = encodeBMP(ctx.getImageData(0, 0, canvas.width, canvas.height));
		const saved = await saveWithDialog(bmpBlob, `screenshot-${sorted[curIdx].id}.bmp`);
		if (saved) status = saved;
	}

	async function deleteCurrent() {
		if (curIdx < 0 || !sorted[curIdx]) return;
		stopPlay();
		const e = sorted[curIdx];
		if (!(await confirmDialog(`Delete screenshot from ${e.captured_at}?`))) return;
		await activityApi.deleteScreenshot(deviceId, e.id);
		await openDate(activeDate);
	}

	function handleKey(e: KeyboardEvent) {
		if (!activeDate) return;
		if (e.key === 'ArrowLeft' || e.key === 'ArrowUp') {
			e.preventDefault();
			step(-1);
		} else if (e.key === 'ArrowRight' || e.key === 'ArrowDown') {
			e.preventDefault();
			step(1);
		} else if (e.key === ' ') {
			e.preventDefault();
			togglePlay();
		}
	}

	$effect(() => {
		if (deviceId) loadDates();
		return () => {
			stopPlay();
			clearImg();
		};
	});
</script>

<svelte:window onkeydown={handleKey} />

<div class="space-y-3">
	<div class="flex items-center justify-between">
		<div class="flex items-center gap-2">
			{#if activeDate}
				<Button size="sm" variant="ghost" onclick={() => { stopPlay(); activeDate = ''; }}><ArrowLeft class="h-3.5 w-3.5" /> Back</Button>
				<h2 class="text-sm font-semibold">Screenshots Viewer: {activeDate}</h2>
			{:else}
				<h2 class="text-sm font-semibold">Screenshots</h2>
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
					<tr><th class="text-left px-3 py-2 font-medium">Date</th><th class="text-left px-3 py-2 font-medium">Screenshots</th><th class="text-left px-3 py-2 font-medium">Total Size</th></tr>
				</thead>
				<tbody class="divide-y divide-border/50">
					{#each dates as g}
						<tr onclick={() => openDate(g.date)} class="cursor-pointer hover:bg-surface-alt/50">
							<td class="px-3 py-2 font-medium text-foreground">{g.date}</td>
							<td class="px-3 py-2 text-muted-foreground">{g.count}</td>
							<td class="px-3 py-2 text-muted-foreground">{formatBytes(g.size_bytes ?? 0)}</td>
						</tr>
					{:else}
						<tr><td colspan="3" class="px-3 py-8 text-center text-muted-foreground">No screenshots recorded yet.</td></tr>
					{/each}
				</tbody>
			</table>
		</div>
	{:else}
		<div class="grid grid-cols-1 lg:grid-cols-[260px_1fr] gap-3 h-[68vh]">
			<div class="rounded-md border border-border bg-surface overflow-y-auto">
				<table class="w-full text-xs">
					<thead class="sticky top-0 bg-surface-alt text-muted-foreground border-b border-border">
						<tr>
							<th class="text-left px-2.5 py-1.5 cursor-pointer" onclick={() => { sortKey = 'captured_at'; sortDesc = !sortDesc; }}>Date/Time</th>
							<th class="text-right px-2.5 py-1.5 cursor-pointer" onclick={() => { sortKey = 'size_bytes'; sortDesc = !sortDesc; }}>Size</th>
						</tr>
					</thead>
					<tbody class="divide-y divide-border/50">
						{#each sorted as e, idx (e.id)}
							<tr
								onclick={() => selectIndex(idx)}
								class={`cursor-pointer ${curIdx === idx ? 'bg-primary/20 font-medium' : 'hover:bg-surface-alt/50'}`}
							>
								<td class="px-2.5 py-1.5">{e.captured_at}</td>
								<td class="px-2.5 py-1.5 text-right text-muted-foreground">{formatBytes(e.size_bytes)}</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>

			<div class="rounded-md border border-border bg-surface flex flex-col overflow-hidden">
				<div class="shrink-0 border-b border-border px-3 py-2 flex flex-wrap items-center gap-1.5">
					<Button size="sm" onclick={() => step(-1)}><ChevronLeft class="h-3.5 w-3.5" /> Back</Button>
					<Button size="sm" onclick={() => step(1)}>Next <ChevronRight class="h-3.5 w-3.5" /></Button>
					<Button size="sm" variant={playing ? 'default' : 'secondary'} onclick={togglePlay}>
						{#if playing}<Pause class="h-3.5 w-3.5" /> Pause{:else}<Play class="h-3.5 w-3.5" /> Play (800ms){/if}
					</Button>
					<Button
						size="sm"
						variant="ghost"
						onclick={() => {
							if (curIdx >= 0 && sorted[curIdx]) {
								timelineAt = sorted[curIdx].captured_at;
								timelineOpen = true;
							}
						}}
					>
						<History class="h-3.5 w-3.5" /> Related Activity
					</Button>
					<div class="ml-auto flex items-center gap-1.5">
						<Button size="sm" variant="secondary" onclick={exportBMP} disabled={!imgUrl}>
							<Download class="h-3.5 w-3.5" /> Export BMP
						</Button>
						<Button size="sm" variant="destructive" onclick={deleteCurrent} disabled={curIdx < 0}>
							<Trash2 class="h-3.5 w-3.5" /> Delete
						</Button>
					</div>
				</div>

				<div class="flex-1 min-h-0 bg-background flex items-center justify-center p-2 overflow-hidden">
					{#if imgUrl}
						<img src={imgUrl} alt="Captured desktop" class="max-h-full max-w-full object-contain rounded" />
					{:else}
						<span class="text-xs text-muted-foreground">Select a screenshot to view</span>
					{/if}
				</div>

				<div class="shrink-0 border-t border-border px-3 py-1.5 text-[11px] text-muted-foreground">
					{status}
				</div>
			</div>
		</div>
	{/if}
</div>

<TimelineModal bind:open={timelineOpen} {deviceId} at={timelineAt} onclose={() => (timelineOpen = false)} />
