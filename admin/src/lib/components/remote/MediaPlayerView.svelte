<script lang="ts">
	import { Play, Pause, Square, Volume2, VolumeX, Upload } from 'lucide-svelte';
	import { sysMgmtCall } from '$api/session';
	import { uploadRemoteBytes, remoteMediaStagingPath } from '$api/files';
	import { inventory } from '$stores/inventory.svelte';
	import Button from '$components/ui/Button.svelte';
	import Input from '$components/ui/Input.svelte';
	import Select from '$components/ui/Select.svelte';

	interface MediaPlayState {
		active?: boolean;
		playing?: boolean;
		ended?: boolean;
		muted?: boolean;
		volume?: number;
		title?: string;
		position_sec?: number;
		duration_sec?: number;
	}

	interface Props {
		deviceId: number;
	}

	let { deviceId }: Props = $props();
	const device = $derived(inventory.devices.find((d) => d.ID === deviceId) ?? null);

	let source = $state('');
	let title = $state('');
	let pickedFile = $state<File | null>(null);
	let fileInput = $state<HTMLInputElement | null>(null);
	let kind = $state<'video' | 'audio'>('video');
	let mode = $state<'fullscreen_locked' | 'windowed_locked' | 'windowed'>('fullscreen_locked');
	let keepOpenAtEnd = $state(true);
	let loop = $state(false);
	let lockInput = $state(false);
	let volume = $state(80);
	let muted = $state(false);
	let status = $state('Idle');
	let busy = $state(false);
	let mediaState = $state<MediaPlayState>({});

	const formatClock = (sec = 0) => `${String(Math.floor(Math.max(0, sec) / 60)).padStart(2, '0')}:${String(Math.floor(Math.max(0, sec)) % 60).padStart(2, '0')}`;

	async function callMedia(op: string, req?: Record<string, unknown>) {
		try {
			const resp = await sysMgmtCall<{ media_state?: MediaPlayState }>(deviceId, req ? { op, media_req: req } : { op });
			if (resp.media_state) {
				mediaState = resp.media_state;
				if (typeof resp.media_state.muted === 'boolean') muted = resp.media_state.muted;
			}
			status = resp.media_state?.active
				? `${resp.media_state.ended ? 'Ended' : resp.media_state.playing ? 'Playing' : 'Paused'}: ${resp.media_state.title || 'Media'}`
				: `OK (${op})`;
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		}
	}

	async function startPlay() {
		const rawSrc = source.trim();
		if (!rawSrc && !pickedFile) return;
		busy = true;
		try {
			let resolvedSrc = rawSrc;
			if (pickedFile && rawSrc === pickedFile.name) {
				resolvedSrc = remoteMediaStagingPath(device?.OS ?? 'windows', pickedFile.name);
				await uploadRemoteBytes(deviceId, resolvedSrc, new Uint8Array(await pickedFile.arrayBuffer()), (sent, total) => {
					status = `Uploading ${pickedFile?.name} (${Math.round((sent / Math.max(1, total)) * 100)}%)...`;
				});
			}
			await callMedia('media.play', {
				kind,
				source: resolvedSrc,
				title: title.trim() || pickedFile?.name || resolvedSrc.split(/[\\/]/).pop() || 'Media',
				mode,
				keep_open_at_end: keepOpenAtEnd,
				loop,
				lock_input: lockInput,
				volume: Number(volume)
			});
		} finally {
			busy = false;
		}
	}

	$effect(() => {
		if (!deviceId) return;
		const iv = setInterval(() => {
			if (mediaState.active) {
				void sysMgmtCall<{ media_state?: MediaPlayState }>(deviceId, { op: 'media.status' }, 4000)
					.then((r) => { if (r.media_state) mediaState = r.media_state; })
					.catch(() => {});
			}
		}, 2000);
		return () => clearInterval(iv);
	});
</script>

<input bind:this={fileInput} type="file" class="hidden" onchange={(e) => { const f = (e.target as HTMLInputElement).files?.[0] ?? null; pickedFile = f; if (f) source = f.name; }} />

<div class="rounded-md border border-border bg-surface p-4 space-y-4 max-w-2xl">
	<h2 class="text-sm font-semibold">Remote Media Player</h2>
	<div class="space-y-3">
		<div class="space-y-1">
			<span class="text-xs text-muted-foreground">Media URL, Remote Path, or Local File</span>
			<div class="flex items-center gap-2">
				<Input bind:value={source} placeholder="https://example.com/video.mp4 or C:\media\clip.mp4" class="flex-1" />
				<Button size="sm" variant="secondary" onclick={() => fileInput?.click()}><Upload class="h-3.5 w-3.5" /> Pick Local File</Button>
			</div>
		</div>
		<label class="block space-y-1">
			<span class="text-xs text-muted-foreground">Window Title (optional)</span>
			<Input bind:value={title} placeholder="Managed Media" />
		</label>
		<div class="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
			<label class="space-y-1 text-xs">
				<span class="text-muted-foreground">Type</span>
				<Select bind:value={kind}><option value="video">Video</option><option value="audio">Audio (Background)</option></Select>
			</label>
			<label class="space-y-1 text-xs">
				<span class="text-muted-foreground">Window Mode</span>
				<Select bind:value={mode}>
					<option value="fullscreen_locked">Fullscreen Locked (No Exit)</option>
					<option value="windowed_locked">Windowed (Admin-Controlled)</option>
					<option value="windowed">Normal Window</option>
				</Select>
			</label>
		</div>
		<div class="flex flex-wrap items-center gap-4 text-xs">
			<label class="inline-flex items-center gap-1.5 cursor-pointer"><input type="checkbox" bind:checked={keepOpenAtEnd} class="accent-primary" /> Keep open at end</label>
			<label class="inline-flex items-center gap-1.5 cursor-pointer"><input type="checkbox" bind:checked={loop} class="accent-primary" /> Loop</label>
			<label class="inline-flex items-center gap-1.5 cursor-pointer"><input type="checkbox" bind:checked={lockInput} class="accent-primary" /> Lock keyboard &amp; mouse</label>
		</div>
		<div class="flex items-center gap-3">
			<span class="text-xs text-muted-foreground w-16 tabular-nums">Volume {volume}%</span>
			<input type="range" min="0" max="100" bind:value={volume} onchange={() => callMedia('media.volume', { volume: Number(volume) })} class="flex-1 accent-primary" />
			<Button size="sm" variant={muted ? 'destructive' : 'secondary'} onclick={() => { muted = !muted; void callMedia('media.mute', { muted }); }}>
				{#if muted}<VolumeX class="h-3.5 w-3.5" /> Unmute{:else}<Volume2 class="h-3.5 w-3.5" /> Mute{/if}
			</Button>
		</div>
		{#if mediaState.active}
			<div class="space-y-1">
				<div class="h-1.5 w-full rounded-sm bg-surface-alt overflow-hidden">
					<div class="h-full bg-primary transition-[width] duration-150" style={`width: ${mediaState.duration_sec ? Math.min(100, ((mediaState.position_sec ?? 0) / mediaState.duration_sec) * 100) : 0}%`}></div>
				</div>
				<div class="flex justify-between text-[11px] text-muted-foreground font-mono">
					<span>{mediaState.title || 'Playing'}</span>
					<span>{formatClock(mediaState.position_sec)} / {formatClock(mediaState.duration_sec)}</span>
				</div>
			</div>
		{/if}
	</div>
	<div class="flex flex-wrap items-center gap-2">
		<Button variant="default" disabled={busy || (!source.trim() && !pickedFile)} onclick={startPlay}><Play class="h-3.5 w-3.5" /> {busy ? 'Starting...' : 'Play'}</Button>
		<Button variant="secondary" onclick={() => callMedia('media.pause')}><Pause class="h-3.5 w-3.5" /> Pause</Button>
		<Button variant="secondary" onclick={() => callMedia('media.resume')}><Play class="h-3.5 w-3.5" /> Resume</Button>
		<Button variant="destructive" onclick={() => callMedia('media.stop')}><Square class="h-3.5 w-3.5" /> Stop</Button>
		<span class="text-xs text-muted-foreground ml-2">{status}</span>
	</div>
</div>
