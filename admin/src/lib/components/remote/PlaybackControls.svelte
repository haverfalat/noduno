<script lang="ts">
	import { Pause, Play, Square, Volume2, VolumeX } from 'lucide-svelte';
	import Button from '$components/ui/Button.svelte';
	import type { bgTasks } from '$stores/bgTasks.svelte';

	let { task }: { task: (typeof bgTasks.items)[number] } = $props();
	const media = $derived(task.media);
	let seeking = $state<number | null>(null);
	let volume = $state<number | null>(null);
	function clock(seconds: number) {
		const n = Math.max(0, Math.floor(seconds || 0));
		return Math.floor(n / 60) + ':' + String(n % 60).padStart(2, '0');
	}
</script>

{#if media && task.onAdjust}
	<div class="flex flex-1 min-w-0 flex-wrap items-center gap-x-3 gap-y-2 text-xs tabular-nums">
		<div class="flex items-center gap-2 flex-1 min-w-[180px] h-7">
			<span class="inline-flex items-center leading-none shrink-0 w-9 text-right justify-end">{clock(seeking ?? media.position)}</span>
			<input aria-label="Seek" class="min-w-12 w-full my-0 block accent-primary" type="range" min="0" max={media.duration || 1} step="0.1"
				disabled={!media.duration} value={seeking ?? media.position}
				oninput={e => seeking = e.currentTarget.valueAsNumber}
				onchange={e => { task.onAdjust?.({ seek_sec: e.currentTarget.valueAsNumber }); seeking = null; }}
				onpointercancel={() => seeking = null} />
			<span class="inline-flex items-center leading-none shrink-0 w-10">{media.duration ? '-' + clock(media.duration - (seeking ?? media.position)) : 'Live'}</span>
		</div>
		<div class="flex items-center gap-2 h-7 w-full sm:w-auto justify-between sm:justify-end shrink-0">
			<div class="flex items-center gap-1.5">
				<Button size="sm" onclick={task.onPause} aria-label={task.paused ? 'Play' : 'Pause'}>
					{#if task.paused}<Play size={14} />{:else}<Pause size={14} />{/if}
				</Button>
				<Button size="sm" variant="ghost" aria-label={media.muted ? 'Unmute' : 'Mute'} onclick={() => task.onAdjust?.({ muted: !media?.muted })}>
					{#if media.muted}<VolumeX size={15} />{:else}<Volume2 size={15} />{/if}
				</Button>
				<input aria-label="Playback volume" type="range" min="0" max="100" class="w-16 sm:w-24 my-0 block accent-primary" value={volume ?? media.volume}
					oninput={e => volume = e.currentTarget.valueAsNumber}
					onchange={e => { task.onAdjust?.({ volume: e.currentTarget.valueAsNumber }); volume = null; }}
					onpointercancel={() => volume = null} />
				<span class="w-9 inline-flex items-center justify-center leading-none text-[11px]">{volume ?? media.volume}%</span>
			</div>
			<Button size="sm" variant="destructive" onclick={task.onStop}><Square size={12} /> Stop</Button>
		</div>
	</div>
{/if}
