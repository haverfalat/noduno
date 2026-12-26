<script lang="ts">
	import Input from '$components/ui/Input.svelte';

	export interface PermissionDef {
		id: string;
		category: string;
		name: string;
		description: string;
		sensitive?: boolean;
	}

	interface Props {
		catalog: PermissionDef[];
		selected: string[];
		readonly?: boolean;
	}

	let { catalog, selected = $bindable<string[]>([]), readonly = false }: Props = $props();
	let filter = $state('');

	const grouped = $derived.by(() => {
		const q = filter.trim().toLowerCase();
		const map = new Map<string, PermissionDef[]>();
		for (const p of catalog) {
			if (q && !p.id.toLowerCase().includes(q) && !p.name.toLowerCase().includes(q) && !p.description.toLowerCase().includes(q) && !p.category.toLowerCase().includes(q)) {
				continue;
			}
			const list = map.get(p.category) ?? [];
			list.push(p);
			map.set(p.category, list);
		}
		return Array.from(map.entries());
	});

	function isChecked(id: string): boolean {
		return selected.includes('*') || selected.includes(id);
	}

	function toggle(id: string) {
		if (readonly) return;
		if (selected.includes(id)) {
			selected = selected.filter((s) => s !== id);
		} else {
			selected = [...selected.filter((s) => s !== '*'), id];
		}
	}

	function setGroup(items: PermissionDef[], on: boolean) {
		if (readonly) return;
		const ids = new Set(items.map((i) => i.id));
		if (on) {
			const next = new Set(selected.filter((s) => s !== '*'));
			for (const id of ids) next.add(id);
			selected = Array.from(next);
		} else {
			selected = selected.filter((s) => s !== '*' && !ids.has(s));
		}
	}
</script>

<div class="space-y-2">
	<div class="flex items-center gap-2">
		<Input bind:value={filter} placeholder="Filter permissions..." class="h-7.5 text-xs flex-1" />
		<span class="text-xs text-muted-foreground tabular-nums shrink-0">
			{selected.includes('*') ? 'All' : selected.length} / {catalog.length}
		</span>
		{#if !readonly}
			<button type="button" class="text-xs text-primary hover:underline shrink-0" onclick={() => (selected = catalog.map((p) => p.id))}>All</button>
			<button type="button" class="text-xs text-muted-foreground hover:text-foreground shrink-0" onclick={() => (selected = [])}>Clear</button>
		{/if}
	</div>

	<div class="max-h-72 overflow-y-auto rounded-[4px] border border-border bg-background divide-y divide-border/60">
		{#each grouped as [category, items] (category)}
			<div>
				<div class="sticky top-0 z-10 flex items-center justify-between bg-surface-alt px-2.5 py-1.5 text-xs font-medium text-foreground border-b border-border/50">
					<span>{category}</span>
					{#if !readonly}
						<span class="flex items-center gap-2 font-normal">
							<button type="button" class="text-primary hover:underline" onclick={() => setGroup(items, true)}>All</button>
							<button type="button" class="text-muted-foreground hover:text-foreground" onclick={() => setGroup(items, false)}>None</button>
						</span>
					{/if}
				</div>
				<div class="divide-y divide-border/30">
					{#each items as p (p.id)}
						<label class={`flex items-start gap-2 px-2.5 py-1.5 text-xs ${readonly ? 'opacity-80' : 'hover:bg-surface-alt/40'}`}>
							<input
								type="checkbox"
								class="mt-0.5 shrink-0"
								checked={isChecked(p.id)}
								disabled={readonly}
								onchange={() => toggle(p.id)}
							/>
							<div class="min-w-0 flex-1">
								<div class="flex items-center gap-2">
									<span class="font-medium text-foreground">{p.name}</span>
									{#if p.sensitive}
										<span class="text-[11px] text-warning">Sensitive</span>
									{/if}
								</div>
								<div class="text-[11px] text-muted-foreground">{p.description}</div>
							</div>
						</label>
					{/each}
				</div>
			</div>
		{:else}
			<div class="px-3 py-6 text-center text-xs text-muted-foreground">No permissions match your filter.</div>
		{/each}
	</div>
</div>
