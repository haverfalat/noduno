<script lang="ts">
	import { Cast, Volume2, Film, Activity, Play, Pause, Square } from 'lucide-svelte';
	import { bgTasks, type BgTaskKind } from '$stores/bgTasks.svelte';
	import PlaybackControls from '$components/remote/PlaybackControls.svelte';
	import Button from '$components/ui/Button.svelte';

	function iconFor(kind: BgTaskKind) {
		if (kind === 'cast') return Cast;
		if (kind === 'audio') return Volume2;
		if (kind === 'media') return Film;
		return Activity;
	}
</script>

{#if bgTasks.items.length > 0}
	<div role="region" aria-label="Background tasks" class="max-h-[30dvh] overflow-y-auto shrink-0 border-b border-border bg-surface-alt/60 divide-y divide-border/60">
		{#each bgTasks.items as task (task.id)}
			{@const Icon = iconFor(task.kind)}
			<div class="px-2 sm:px-3.5 py-1.5 flex flex-wrap items-center gap-x-2.5 gap-y-1.5 text-xs min-h-9">
				<div class="inline-flex items-center gap-1.5 min-w-0 max-w-[65%] sm:max-w-[40%] h-7">
					<Icon class="h-3.5 w-3.5 text-primary shrink-0" />
					<span title={task.label} class="font-medium text-foreground leading-normal truncate">{task.label}</span>
				</div>
				{#if task.onAdjust}
					<div class="flex-1 min-w-[260px] flex items-center"><PlaybackControls {task} /></div>
				{:else}
				{#if typeof task.progress === 'number' && task.progress >= 0}
					<div class="hidden min-[420px]:block w-10 sm:w-28 h-1.5 rounded-sm bg-background overflow-hidden shrink-0">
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
				{/if}
			</div>
		{/each}
	</div>
{/if}
