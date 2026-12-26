<script lang="ts">
	import { Cast, Volume2, Film, Activity, Play, Pause, Square } from 'lucide-svelte';
	import { bgTasks, type BgTaskKind } from '$stores/bgTasks.svelte';
	import Button from '$components/ui/Button.svelte';

	function iconFor(kind: BgTaskKind) {
		if (kind === 'cast') return Cast;
		if (kind === 'audio') return Volume2;
		if (kind === 'media') return Film;
		return Activity;
	}
</script>

{#if bgTasks.items.length > 0}
	<div class="shrink-0 border-b border-border bg-surface-alt/60 divide-y divide-border/60">
		{#each bgTasks.items as task (task.id)}
			{@const Icon = iconFor(task.kind)}
			<div class="px-3.5 py-1.5 flex items-center gap-3 text-xs">
				<Icon class="h-3.5 w-3.5 text-primary shrink-0" />
				<span class="font-medium text-foreground truncate">{task.label}</span>
				{#if typeof task.progress === 'number' && task.progress >= 0}
					<div class="w-28 h-1.5 rounded-sm bg-background overflow-hidden shrink-0">
						<div
							class="h-full bg-primary transition-[width] duration-75"
							style={`width: ${Math.max(0, Math.min(100, Math.round(task.progress * 100)))}%`}
						></div>
					</div>
				{/if}
				<div class="ml-auto flex items-center gap-1.5 shrink-0">
					{#if task.onPause}
						<Button size="sm" variant="secondary" onclick={task.onPause}>
							{#if task.paused}
								<Play class="h-3 w-3" /> Resume
							{:else}
								<Pause class="h-3 w-3" /> Pause
							{/if}
						</Button>
					{/if}
					{#if task.onStop}
						<Button size="sm" variant="destructive" onclick={task.onStop}>
							<Square class="h-3 w-3" /> Stop
						</Button>
					{/if}
				</div>
			</div>
		{/each}
	</div>
{/if}
