<script lang="ts">
	import { RefreshCw } from 'lucide-svelte';
	import { opsApi } from '$api/endpoints';
	import Button from '$components/ui/Button.svelte';

	interface ActionItem {
		id: string;
		name: string;
		category: string;
		description: string;
		risk?: string;
		bulk_eligible?: boolean;
		schedule_eligible?: boolean;
	}

	let actions = $state<ActionItem[]>([]);
	let loading = $state(false);

	async function load() {
		loading = true;
		try {
			const raw = (await opsApi.actions()) as ActionItem[];
			actions = Array.isArray(raw) ? raw.filter((a) => a && a.name) : [];
		} finally {
			loading = false;
		}
	}

	$effect(() => {
		void load();
	});
</script>

<div class="flex flex-col h-full">
	<div class="page-toolbar shrink-0 md:h-11 border-b border-border bg-surface px-4 flex items-center justify-between">
		<div class="flex items-center gap-2">
			<h1 class="text-sm font-semibold">Bulk Actions Catalog</h1>
			<span class="text-xs text-muted-foreground tabular-nums">{actions.length} actions</span>
		</div>
		<Button size="sm" variant="ghost" onclick={load}>
			<RefreshCw class={`h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`} /> Refresh
		</Button>
	</div>
	<div class="flex-1 overflow-y-auto">
		<table class="w-full text-xs border-collapse">
			<thead class="sticky top-0 z-10 bg-surface-alt text-muted-foreground border-b border-border">
				<tr>
					<th class="text-left px-3 py-2 font-medium">Category</th>
					<th class="text-left px-3 py-2 font-medium">Action</th>
					<th class="text-left px-3 py-2 font-medium">Risk</th>
					<th class="text-left px-3 py-2 font-medium">Description</th>
				</tr>
			</thead>
			<tbody class="divide-y divide-border/50">
				{#each actions as a (a.id)}
					<tr class="hover:bg-surface-alt/40">
						<td class="px-3 py-2 text-muted-foreground whitespace-nowrap">{a.category}</td>
						<td class="px-3 py-2 font-medium text-foreground whitespace-nowrap">{a.name}</td>
						<td class="px-3 py-2 whitespace-nowrap">
							<span class={a.risk === 'high' ? 'text-destructive' : a.risk === 'medium' ? 'text-warning' : 'text-muted-foreground'}>
								{a.risk || 'low'}
							</span>
						</td>
						<td class="px-3 py-2 text-muted-foreground">{a.description}</td>
					</tr>
				{:else}
					<tr><td colspan="4" class="px-3 py-8 text-center text-muted-foreground">No actions available.</td></tr>
				{/each}
			</tbody>
		</table>
	</div>
</div>
