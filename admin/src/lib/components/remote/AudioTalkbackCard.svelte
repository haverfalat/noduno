<script lang="ts">
	import { Mic, MicOff, Volume2, RefreshCw } from 'lucide-svelte';
	import { openSession, type RemoteSession } from '$api/session';
	import type { OutputDevice } from '$api/types';
	import { encodeBase64, pcmRMS, listLocalMicrophones, startLocalAudioCapture, type LocalAudioCapture } from '$utils/media';
	import Button from '$components/ui/Button.svelte';
	import Select from '$components/ui/Select.svelte';

	interface Props {
		deviceId: number;
		remoteOutputs?: OutputDevice[];
		compact?: boolean;
	}

	let { deviceId, remoteOutputs = [], compact = false }: Props = $props();

	let sourceMode = $state<'mic' | 'system'>('mic');
	let localMics = $state<{ deviceId: string; label: string }[]>([]);
	let selectedMic = $state('');
	let targetOutput = $state('default');
	let talking = $state(false);
	let connecting = $state(false);
	let vuLevel = $state(0);
	let status = $state('Idle');

	let session: RemoteSession | null = null;
	let capture: LocalAudioCapture | null = null;
	let lastVuAt = 0;

	const outputOptions = $derived.by(() => [
		{ value: 'default', label: 'Default Remote Output' },
		{ value: 'all', label: 'All Remote Outputs' },
		...remoteOutputs.map((o) => ({ value: o.ID, label: o.Default ? `${o.Name} (Default)` : o.Name }))
	]);

	async function loadMics() {
		localMics = await listLocalMicrophones();
	}

	async function startTalk() {
		stopTalk();
		connecting = true;
		status = sourceMode === 'mic' ? 'Opening microphone...' : 'Select tab/screen with audio...';
		try {
			const rate = 24000;
			const s = await openSession(deviceId, 'audio');
			session = s;
			s.onMessage((msg) => {
				if (msg.kind === 'error' && typeof msg.error === 'string') {
					status = `Remote playback error: ${msg.error}`;
					stopTalk();
				}
			});
			s.onClose(() => { if (session === s) stopTalk(); });
			s.send({ kind: 'talk_start', device: targetOutput, sample_rate: rate, channels: 1 });

			capture = await startLocalAudioCapture({
				mode: sourceMode,
				deviceId: selectedMic,
				sampleRate: rate,
				onEnded: () => stopTalk(),
				onChunk: (pcm) => {
					session?.send({ kind: 'talk_data', sample_rate: rate, channels: 1, data: encodeBase64(pcm) });
					const now = performance.now();
					if (now - lastVuAt >= 50) { lastVuAt = now; vuLevel = Math.min(100, Math.round(pcmRMS(pcm) * 250)); }
				}
			});
			if (sourceMode === 'mic') await loadMics();

			talking = true;
			status = `Live (${outputOptions.find((o) => o.value === targetOutput)?.label ?? targetOutput})`;
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
			stopTalk();
		} finally {
			connecting = false;
		}
	}

	function stopTalk() {
		capture?.stop(); capture = null;
		if (session) {
			const old = session; session = null;
			old.send({ kind: 'talk_stop' });
			old.close();
		}
		talking = false;
		vuLevel = 0;
	}

	$effect(() => {
		void loadMics();
		return () => stopTalk();
	});
</script>

<div class="rounded-md border border-border bg-surface p-3.5 space-y-2.5">
	<div class="flex items-center justify-between gap-2">
		<div class="flex items-center gap-2 min-w-0">
			{#if sourceMode === 'mic'}<Mic class="h-4 w-4 text-primary shrink-0" />{:else}<Volume2 class="h-4 w-4 text-primary shrink-0" />{/if}
			<h3 class="text-xs font-semibold truncate">Talk to Device</h3>
		</div>
		<div class="flex items-center gap-1.5 shrink-0">
			<Button size="sm" variant={sourceMode === 'mic' ? 'default' : 'secondary'} disabled={talking} onclick={() => (sourceMode = 'mic')}>Mic</Button>
			<Button size="sm" variant={sourceMode === 'system' ? 'default' : 'secondary'} disabled={talking} onclick={() => (sourceMode = 'system')}>System</Button>
			<Button size="sm" variant="ghost" onclick={loadMics} title="Refresh local microphones"><RefreshCw class="h-3.5 w-3.5" /></Button>
			{#if !talking}
				<Button size="sm" variant="default" onclick={startTalk} disabled={connecting}><Mic class="h-3.5 w-3.5" /> {connecting ? '...' : 'Talk'}</Button>
			{:else}
				<Button size="sm" variant="destructive" onclick={stopTalk}><MicOff class="h-3.5 w-3.5" /> Stop</Button>
			{/if}
		</div>
	</div>

	<div class={`grid gap-2 ${compact ? 'grid-cols-1' : 'grid-cols-1 sm:grid-cols-2'}`}>
		{#if sourceMode === 'mic'}
			<Select bind:value={selectedMic} disabled={talking}>
				<option value="">Default Local Microphone</option>
				{#each localMics as m (m.deviceId)}<option value={m.deviceId}>{m.label}</option>{/each}
			</Select>
		{:else}
			<div class="h-8 px-2.5 rounded border border-border bg-background flex items-center text-xs text-muted-foreground">
				Browser Tab / System Audio Picker
			</div>
		{/if}
		<Select bind:value={targetOutput} disabled={talking}>
			{#each outputOptions as opt (opt.value)}<option value={opt.value}>{opt.label}</option>{/each}
		</Select>
	</div>

	<div class="space-y-1">
		<div class="h-1.5 w-full rounded-sm bg-surface-alt overflow-hidden">
			<div class="h-full bg-success transition-[width] duration-75" style={`width: ${vuLevel}%`}></div>
		</div>
		<div class="text-[11px] text-muted-foreground truncate">{status}</div>
	</div>
</div>
