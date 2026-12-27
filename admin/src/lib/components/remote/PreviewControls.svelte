<script lang="ts">
	let { zoom = $bindable(1), savedNotice = '' }: { zoom?: number; savedNotice?: string } = $props();
</script>

<div class="shrink-0 flex flex-wrap items-center gap-x-3 px-2.5 py-1 text-xs border-t border-border bg-surface">
	<label class="inline-flex items-center gap-1.5 text-muted-foreground">
		<span>Zoom</span>
		<select aria-label="Preview zoom" class="rounded-[4px] border border-border bg-background px-1 py-0.5 text-left text-xs text-foreground" bind:value={zoom}>
			{#each [1, 1.5, 2, 3] as n}
				<option value={n}>{Math.round(n * 100)}%</option>
			{/each}
		</select>
	</label>
	{#if savedNotice}
		<span class="text-success truncate" title={savedNotice}>{savedNotice}</span>
	{/if}
</div>
