<script lang="ts">
	import { activityApi } from '$api/endpoints';
	import type { ActivityTimeline } from '$api/types';
	import Modal from '$components/ui/Modal.svelte';
	import Badge from '$components/ui/Badge.svelte';

	interface Props {
		open: boolean;
		deviceId: number;
		at: string;
		onclose: () => void;
	}

	let { open = $bindable(false), deviceId, at, onclose }: Props = $props();
	let tl = $state<ActivityTimeline | null>(null);
	let loading = $state(false);

	$effect(() => {
		if (open && deviceId && at) {
			loading = true;
			activityApi
				.timeline(deviceId, at, 120)
				.then((r) => (tl = r))
				.finally(() => (loading = false));
		}
	});
</script>

<Modal bind:open title="Related Activity Timeline" subtitle={`Within ±2 minutes of ${at}`} widthClass="max-w-3xl" {onclose}>
	{#if loading}
		<div class="py-10 text-center text-xs text-muted-foreground">Loading correlated activity...</div>
	{:else if tl}
		<div class="space-y-4">
			<div>
				<h3 class="text-xs font-semibold mb-1.5">Applications ({tl.apps?.length ?? 0})</h3>
				<div class="rounded border border-border overflow-x-auto">
					<table class="w-full text-xs">
						<thead class="bg-surface-alt text-muted-foreground">
							<tr><th class="text-left px-2.5 py-1.5 whitespace-nowrap">Time</th><th class="text-left px-2.5 py-1.5 whitespace-nowrap">App</th><th class="text-left px-2.5 py-1.5 whitespace-nowrap">Title</th><th class="text-left px-2.5 py-1.5 whitespace-nowrap">Duration</th></tr>
						</thead>
						<tbody class="divide-y divide-border/50">
							{#each tl.apps ?? [] as a}
								<tr>
									<td class="px-2.5 py-1.5 whitespace-nowrap text-muted-foreground">{a.started_at}</td>
									<td class="px-2.5 py-1.5 font-medium whitespace-nowrap">{a.app_name}</td>
									<td class="px-2.5 py-1.5 whitespace-nowrap" title={a.window_title}>{a.window_title}</td>
									<td class="px-2.5 py-1.5 whitespace-nowrap">{a.duration_s}s</td>
								</tr>
							{:else}
								<tr><td colspan="4" class="px-2.5 py-3 text-center text-muted-foreground">No nearby application sessions</td></tr>
							{/each}
						</tbody>
					</table>
				</div>
			</div>

			<div>
				<h3 class="text-xs font-semibold mb-1.5">Disk Activity ({tl.disk?.length ?? 0})</h3>
				<div class="rounded border border-border overflow-x-auto">
					<table class="w-full text-xs">
						<thead class="bg-surface-alt text-muted-foreground">
							<tr><th class="text-left px-2.5 py-1.5 whitespace-nowrap">Time</th><th class="text-left px-2.5 py-1.5 whitespace-nowrap">Event</th><th class="text-left px-2.5 py-1.5 whitespace-nowrap">Path 1</th><th class="text-left px-2.5 py-1.5 whitespace-nowrap">Path 2</th></tr>
						</thead>
						<tbody class="divide-y divide-border/50">
							{#each tl.disk ?? [] as d}
								<tr>
									<td class="px-2.5 py-1.5 whitespace-nowrap text-muted-foreground">{d.event_time}</td>
									<td class="px-2.5 py-1.5 whitespace-nowrap"><Badge variant={d.event_type === 'created' ? 'success' : d.event_type === 'deleted' ? 'destructive' : 'warning'}>{d.event_type}</Badge></td>
									<td class="px-2.5 py-1.5 whitespace-nowrap font-mono text-[11px]" title={d.path1}>{d.path1}</td>
									<td class="px-2.5 py-1.5 whitespace-nowrap font-mono text-[11px]" title={d.path2}>{d.path2 || '-'}</td>
								</tr>
							{:else}
								<tr><td colspan="4" class="px-2.5 py-3 text-center text-muted-foreground">No nearby disk events</td></tr>
							{/each}
						</tbody>
					</table>
				</div>
			</div>
		</div>
	{/if}
</Modal>
