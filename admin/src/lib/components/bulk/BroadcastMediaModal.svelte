<script lang="ts">
	import { Play, Pause, Square, Upload } from 'lucide-svelte';
	import { sysMgmtCall } from '$api/session';
	import { uploadRemoteBytes, remoteMediaStagingPath } from '$api/files';
	import { bgTasks } from '$stores/bgTasks.svelte';
	import type { Device } from '$api/types';
	import Button from '$components/ui/Button.svelte';
	import Input from '$components/ui/Input.svelte';
	import Select from '$components/ui/Select.svelte';
	import Modal from '$components/ui/Modal.svelte';

	interface Props {
		open: boolean;
		targets: Device[];
		onclose: () => void;
	}

	let { open = $bindable(), targets, onclose }: Props = $props();
	let source = $state('');
	let pickedFile = $state<File | null>(null);
	let fileInput = $state<HTMLInputElement | null>(null);
	let kind = $state<'video' | 'audio'>('video');
	let mode = $state<'fullscreen_locked' | 'windowed_locked' | 'windowed'>('fullscreen_locked');
	let keepOpenAtEnd = $state(true);
	let loop = $state(false);
	let volume = $state(80);
	let playing = $state(false);
	let paused = $state(false);
	let busy = $state(false);
	let status = $state('Enter a remote path, https:// URL, or pick a local file to push and play.');

	const onlineTargets = $derived(targets.filter((d) => d.Online));

	async function startBroadcast() {
		const rawSrc = source.trim();
		if (!rawSrc && !pickedFile) { status = 'Enter a remote path, URL, or pick a local file.'; return; }
		if (onlineTargets.length === 0) { status = 'No online devices selected.'; return; }
		busy = true;
		status = `Starting media on ${onlineTargets.length} device(s)...`;
		let started = 0;
		const title = pickedFile ? pickedFile.name : rawSrc.split(/[\\/]/).pop() || 'Media';
		const fileBytes = pickedFile && rawSrc === pickedFile.name ? new Uint8Array(await pickedFile.arrayBuffer()) : null;

		await Promise.all(
			onlineTargets.map(async (dev) => {
				try {
					let resolvedSrc = rawSrc;
					if (fileBytes && pickedFile) {
						resolvedSrc = remoteMediaStagingPath(dev.OS, pickedFile.name);
						status = `Uploading ${pickedFile.name} to ${dev.Host}...`;
						await uploadRemoteBytes(dev.ID, resolvedSrc, fileBytes);
					}
					await sysMgmtCall(dev.ID, {
						op: 'media.play',
						media_req: { kind, source: resolvedSrc, title, mode, keep_open_at_end: keepOpenAtEnd, loop, volume: Number(volume) }
					});
					started++;
				} catch { /* skip */ }
			})
		);
		busy = false;
		if (started === 0) status = 'Failed to start playback on any target device.';
		else {
			playing = true; paused = false;
			const lbl = `Broadcast Media (${started} / ${onlineTargets.length}): ${title}`;
			status = lbl;
			const syncBg = () => {
				bgTasks.upsert({
					id: 'broadcast:media',
					kind: 'media',
					label: paused ? `Broadcast Media (Paused): ${title}` : lbl,
					paused,
					onPause: () => void togglePause().then(syncBg),
					onStop: () => void stopAll()
				});
			};
			syncBg();
			onclose();
		}
	}

	async function togglePause() {
		paused = !paused;
		await Promise.all(onlineTargets.map((d) => sysMgmtCall(d.ID, { op: paused ? 'media.pause' : 'media.resume' }).catch(() => {})));
		status = paused ? 'Paused broadcast media.' : 'Resumed broadcast media.';
	}

	async function stopAll() {
		await Promise.all(onlineTargets.map((d) => sysMgmtCall(d.ID, { op: 'media.stop' }).catch(() => {})));
		playing = false; paused = false;
		bgTasks.remove('broadcast:media');
		status = 'Stopped media playback on all targets.';
	}
</script>

<input bind:this={fileInput} type="file" class="hidden" onchange={(e) => { const f = (e.target as HTMLInputElement).files?.[0] ?? null; pickedFile = f; if (f) source = f.name; }} />

<Modal bind:open title={`Broadcast Media (${onlineTargets.length} devices)`} widthClass="max-w-lg" {onclose}>
	<div class="space-y-3.5">
		<div class="flex items-center gap-2">
			<Input bind:value={source} placeholder="Remote path, https:// URL, or pick a local file" class="flex-1" />
			<Button size="sm" variant="secondary" onclick={() => fileInput?.click()}><Upload class="h-3.5 w-3.5" /> Local File</Button>
		</div>
		<div class="grid grid-cols-2 gap-2">
			<label class="block space-y-1 text-xs">
				<span class="block text-muted-foreground">Type</span>
				<Select bind:value={kind} class="w-full"><option value="video">Video</option><option value="audio">Audio (Background)</option></Select>
			</label>
			<label class="block space-y-1 text-xs">
				<span class="block text-muted-foreground">Window Mode</span>
				<Select bind:value={mode} class="w-full">
					<option value="fullscreen_locked">Fullscreen Locked (No Exit)</option>
					<option value="windowed_locked">Windowed (Admin-Controlled)</option>
					<option value="windowed">Normal Window</option>
				</Select>
			</label>
		</div>
		<div class="flex flex-wrap items-center gap-4 text-xs">
			<label class="inline-flex items-center gap-1.5 cursor-pointer"><input type="checkbox" bind:checked={keepOpenAtEnd} class="accent-primary" /> Keep open at end</label>
			<label class="inline-flex items-center gap-1.5 cursor-pointer"><input type="checkbox" bind:checked={loop} class="accent-primary" /> Loop</label>
		</div>
		<label class="block space-y-1 text-xs">
			<div class="flex justify-between"><span class="text-muted-foreground">Volume</span><span>{volume}%</span></div>
			<input type="range" min="0" max="100" bind:value={volume} class="w-full accent-primary" />
		</label>
		<div class="rounded border border-border bg-surface-alt/50 px-3 py-2 text-xs text-muted-foreground">{status}</div>
	</div>
	{#snippet footer()}
		{#if playing}
			<Button variant="destructive" onclick={stopAll}><Square class="h-3.5 w-3.5" /> Stop All</Button>
			<Button variant="secondary" onclick={togglePause}>{#if paused}<Play class="h-3.5 w-3.5" /> Resume{:else}<Pause class="h-3.5 w-3.5" /> Pause{/if}</Button>
		{:else}
			<Button variant="ghost" onclick={onclose}>Cancel</Button>
			<Button variant="default" onclick={startBroadcast} disabled={busy || onlineTargets.length === 0}>
				<Play class="h-3.5 w-3.5" /> {busy ? 'Starting...' : 'Start Broadcast Media'}
			</Button>
		{/if}
	{/snippet}
</Modal>
