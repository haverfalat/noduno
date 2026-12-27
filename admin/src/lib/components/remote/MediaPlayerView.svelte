<script lang="ts">
	import { Film, Upload, Play, Music, X } from 'lucide-svelte';
	import { mediaTask, playMedia } from '$lib/media/playback.svelte';
	import type { Device } from '$api/types';
	import Button from '$components/ui/Button.svelte';
	import Input from '$components/ui/Input.svelte';
	import Select from '$components/ui/Select.svelte';
	import PlaybackControls from './PlaybackControls.svelte';

	let { targets, onstarted }: { targets: Device[]; onstarted?: () => void } = $props();
	const online = $derived(targets.filter(d => d.Online));
	const current = $derived(targets.map(d => mediaTask(d.ID)).find(Boolean));
	const grouped = $derived(current?.media?.bulk || (current && targets.length > 1));
	let source = $state('');
	let file = $state<File | null>(null);
	let picker: HTMLInputElement;
	let kind = $state('video');
	let mode = $state('fullscreen_locked');
	let title = $state('');
	let keep = $state(false);
	let loop = $state(false);
	let muted = $state(false);
	let volume = $state(80);
	let error = $state('');
	let busy = $state(false);

	function pick() {
		file = picker.files?.[0] ?? null;
		picker.value = '';
		if (file) kind = file.type.startsWith('audio/') || /\.(wav|mp3|m4a|ogg|flac|aac)$/i.test(file.name) ? 'audio' : 'video';
	}

	async function start() {
		if (busy || current) return;
		error = '';
		busy = true;
		try {
			let src = source.trim();
			if (file && !file.size) throw new Error('The selected file is empty.');
			if (!file && /^https?:/i.test(src)) {
				const url = new URL(src);
				if (url.username || url.password) throw new Error('Use a direct media URL without credentials.');
				src = url.href;
			}
			await playMedia(online, file ?? src, {
				title: title.trim() || file?.name || 'Media', mode: kind === 'audio' ? 'windowed' : mode,
				kind, keep_open_at_end: keep, loop, volume: Number(volume), muted
			});
			onstarted?.();
		} catch (e) {
			error = e instanceof Error ? e.message : String(e);
		} finally { busy = false; }
	}
</script>

<div class="w-full min-w-0 space-y-4 text-xs">
	{#if !onstarted}
		<div class="flex items-center justify-between gap-2">
			<h2 class="text-base font-semibold">Media player</h2>
			<span class="text-muted-foreground truncate">{targets[0]?.Host}</span>
		</div>
	{/if}
	{#if current}
		<div class="rounded-md border border-primary/40 bg-primary/5 p-3 space-y-2">
			{#if grouped && !busy}
				<p class="font-medium">This device is part of a broadcast. Use the top bar to control playback.</p>
			{:else}
				<p class="font-medium">{current.label}</p>
				{#if current.onAdjust}<PlaybackControls task={current} />{/if}
			{/if}
		</div>
	{/if}
	<fieldset disabled={busy || !!current} class="min-w-0 grid gap-4 disabled:opacity-50">
		<section class="min-w-0 rounded-md border border-border bg-surface p-4 space-y-3">
			<h3 class="font-semibold text-sm">Source</h3>
			<input bind:this={picker} type="file" class="hidden" accept="audio/*,video/*" onchange={pick} />
			{#if file}
				<div class="flex items-center gap-2 rounded border border-border p-2">
					<span class="truncate flex-1">{file.name}</span>
					<span>{(file.size / 1048576).toFixed(1)} MB</span>
					<Button size="sm" aria-label="Remove file" onclick={() => file = null}><X size={14} /></Button>
				</div>
			{:else}
				<div class="flex flex-wrap gap-2">
					<Input class="min-w-0 flex-1 basis-56" aria-label="Media URL or path" placeholder="Direct media URL or device file path" bind:value={source} />
					<Button onclick={() => picker.click()}><Upload size={15} /> Upload file</Button>
				</div>
				<p class="text-muted-foreground">Each device needs access to the link or path. Use a direct audio or video link.</p>
			{/if}
			<Input bind:value={title} aria-label="Window title" placeholder="Window title (optional)" />
		</section>
		<div class="grid gap-4 grid-cols-[repeat(auto-fit,minmax(min(100%,19rem),1fr))]">
			<section class="rounded-md border border-border bg-surface p-4 space-y-3">
				<h3 class="text-sm font-semibold">Playback</h3>
				<div class="flex gap-2">
					<Button class="flex-1" variant={kind === 'video' ? 'default' : 'secondary'} onclick={() => kind = 'video'}><Film size={15} /> Video</Button>
					<Button class="flex-1" variant={kind === 'audio' ? 'default' : 'secondary'} onclick={() => kind = 'audio'}><Music size={15} /> Audio</Button>
				</div>
				{#if kind === 'video'}
					<Select aria-label="Display mode" class="w-full" bind:value={mode}>
						<option value="fullscreen_locked">Fullscreen</option>
						<option value="windowed">Windowed</option>
					</Select>
				{:else}
					<p class="text-muted-foreground">Audio plays without a video window.</p>
				{/if}
			</section>
			<section class="rounded-md border border-border bg-surface p-4 space-y-3">
				<div class="flex justify-between"><h3 class="text-sm font-semibold">Volume</h3><span>{volume}%</span></div>
				<input aria-label="Starting volume" type="range" min="0" max="100" class="w-full accent-primary" bind:value={volume} />
				<div class="flex flex-wrap gap-3">
					<label class="flex gap-2 items-center"><input type="checkbox" bind:checked={muted} /> Mute</label>
					<label class="flex gap-2 items-center"><input type="checkbox" bind:checked={loop} /> Loop</label>
					<label class="flex gap-2 items-center"><input type="checkbox" bind:checked={keep} disabled={loop} /> Keep open at end</label>
				</div>
			</section>
		</div>
		<div class="flex flex-wrap gap-3 items-center justify-between">
			<span class="text-muted-foreground">{online.length} of {targets.length} online</span>
			<Button variant="default" disabled={busy || !!current || !online.length || (!file && !source.trim())} onclick={start}>
				<Play size={15} /> {busy ? 'Preparing...' : online.length > 1 ? 'Start broadcast' : 'Play'}
			</Button>
		</div>
	</fieldset>
	{#if error}<p role="alert" class="text-destructive break-words">{error}</p>{/if}
</div>
