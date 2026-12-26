<script lang="ts">
	import { Volume2, Square, RefreshCw } from 'lucide-svelte';
	import { openSession, type RemoteSession } from '$api/session';
	import type { Device } from '$api/types';
	import { encodeBase64, pcmRMS, listLocalMicrophones, startLocalAudioCapture, type LocalAudioCapture } from '$utils/media';
	import { bgTasks } from '$stores/bgTasks.svelte';
	import Button from '$components/ui/Button.svelte';
	import Select from '$components/ui/Select.svelte';
	import Modal from '$components/ui/Modal.svelte';

	interface Props {
		open: boolean;
		targets: Device[];
		onclose: () => void;
	}

	let { open = $bindable(), targets, onclose }: Props = $props();
	let localMics = $state<{ deviceId: string; label: string }[]>([]);
	let selectedMic = $state('');
	let targetOutput = $state<'default' | 'all'>('default');
	let broadcasting = $state(false);
	let vuLevel = $state(0);
	let status = $state('Ready to broadcast microphone audio to selected devices.');

	let sessions: RemoteSession[] = [];
	let capture: LocalAudioCapture | null = null;
	let lastVuAt = 0;

	const onlineTargets = $derived(targets.filter((d) => d.Online));

	async function loadMics() {
		localMics = await listLocalMicrophones();
	}

	async function startBroadcast() {
		stopBroadcast();
		if (onlineTargets.length === 0) { status = 'No online devices selected.'; return; }
		status = `Connecting audio broadcast to ${onlineTargets.length} device(s)...`;
		try {
			const rate = 24000;
			const opened: RemoteSession[] = [];
			await Promise.all(
				onlineTargets.map(async (dev) => {
					try {
						const s = await openSession(dev.ID, 'audio');
						s.send({ kind: 'talk_start', device: targetOutput, sample_rate: rate, channels: 1 });
						opened.push(s);
					} catch { /* skip */ }
				})
			);
			if (opened.length === 0) { stopBroadcast(); status = 'Failed to connect to any target device.'; return; }
			sessions = opened;

			capture = await startLocalAudioCapture({
				mode: 'mic',
				deviceId: selectedMic,
				sampleRate: rate,
				onChunk: (pcm) => {
					if (sessions.length === 0) return;
					const payload = { kind: 'talk_data', sample_rate: rate, channels: 1, data: encodeBase64(pcm) };
					for (const s of sessions) s.send(payload);
					const now = performance.now();
					if (now - lastVuAt >= 80) {
						lastVuAt = now;
						const lvl = Math.min(100, Math.round(pcmRMS(pcm) * 250));
						vuLevel = lvl;
						bgTasks.upsert({
							id: 'broadcast:audio',
							kind: 'audio',
							label: `Broadcast Audio (${sessions.length} / ${onlineTargets.length} device(s))`,
							progress: lvl / 100,
							onStop: () => stopBroadcast()
						});
					}
				}
			});
			await loadMics();
			broadcasting = true;
			status = `Broadcasting live to ${sessions.length} / ${onlineTargets.length} device(s)`;
			bgTasks.upsert({
				id: 'broadcast:audio',
				kind: 'audio',
				label: `Broadcast Audio (${sessions.length} / ${onlineTargets.length} device(s))`,
				progress: 0,
				onStop: () => stopBroadcast()
			});
			onclose();
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
			stopBroadcast();
		}
	}

	function stopBroadcast() {
		capture?.stop(); capture = null;
		for (const s of sessions) { s.send({ kind: 'talk_stop' }); s.close(); }
		sessions = [];
		broadcasting = false;
		vuLevel = 0;
		bgTasks.remove('broadcast:audio');
	}

	$effect(() => {
		if (open) void loadMics();
	});
</script>

<Modal bind:open title={`Broadcast Audio (${onlineTargets.length} devices)`} widthClass="max-w-lg" {onclose}>
	<div class="space-y-4">
		<div class="space-y-1.5">
			<div class="flex items-center justify-between">
				<span class="text-xs text-muted-foreground">Local Source</span>
				<Button size="sm" variant="ghost" onclick={loadMics}><RefreshCw class="h-3.5 w-3.5" /></Button>
			</div>
			<Select bind:value={selectedMic} disabled={broadcasting}>
				<option value="">Default Local Microphone</option>
				{#each localMics as m (m.deviceId)}<option value={m.deviceId}>{m.label}</option>{/each}
			</Select>
		</div>
		<label class="block space-y-1.5 text-xs">
			<span class="text-muted-foreground">Remote Output</span>
			<Select bind:value={targetOutput} disabled={broadcasting}>
				<option value="default">Default Remote Output</option>
				<option value="all">All Remote Outputs</option>
			</Select>
		</label>
		<div class="space-y-1.5">
			<div class="h-1.5 w-full rounded-sm bg-surface-alt overflow-hidden">
				<div class="h-full bg-success transition-[width] duration-75" style={`width: ${vuLevel}%`}></div>
			</div>
			<div class="text-xs text-muted-foreground">{status}</div>
		</div>
	</div>
	{#snippet footer()}
		{#if broadcasting}
			<Button variant="destructive" onclick={stopBroadcast}><Square class="h-3.5 w-3.5" /> Stop Broadcast</Button>
		{:else}
			<Button variant="ghost" onclick={onclose}>Cancel</Button>
			<Button variant="default" onclick={startBroadcast} disabled={onlineTargets.length === 0}>
				<Volume2 class="h-3.5 w-3.5" /> Start Broadcast
			</Button>
		{/if}
	{/snippet}
</Modal>
