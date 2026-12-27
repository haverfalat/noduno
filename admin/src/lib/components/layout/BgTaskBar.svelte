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
	<div role="region" aria-label="Background tasks" class="max-h-[34dvh] overflow-y-auto shrink-0 border-b border-border bg-surface-alt/60 divide-y divide-border/70">
		{#each bgTasks.items as task (task.id)}
			{@const Icon = iconFor(task.kind)}
			<div class="px-3 sm:px-4 py-2 sm:py-1.5 flex flex-wrap items-center gap-x-3 gap-y-2 text-xs min-h-10">
				<div class="inline-flex items-center gap-2 min-w-0 max-w-full sm:max-w-[40%] h-6 shrink-0">
					<Icon class="h-3.5 w-3.5 text-primary shrink-0" />
					<span title={task.label} class="font-medium text-foreground leading-normal truncate">{task.label}</span>
				</div>
				{#if task.onAdjust}
					<div class="w-full lg:w-auto lg:flex-1 min-w-0 flex items-center"><PlaybackControls {task} /></div>
				{:else}
					{#if typeof task.progress === 'number' && task.progress >= 0}
						<div class="hidden min-[420px]:block w-16 sm:w-28 h-1.5 rounded-sm bg-background overflow-hidden shrink-0">
							<div
								class="h-full bg-primary transition-[width] duration-75"
								style={`width: ${Math.max(0, Math.min(100, Math.round(task.progress * 100)))}%`}
							></div>
						</div>
					{/if}
					<div class="ml-auto flex items-center gap-2 shrink-0">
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
