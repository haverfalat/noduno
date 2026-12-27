<script lang="ts">
	import { bgTasks } from '$stores/bgTasks.svelte';
	import { Headphones, Mic, Volume2, Square, Circle, RefreshCw } from 'lucide-svelte';
	import { openSession, type RemoteSession } from '$api/session';
	import type { InputDevice, OutputDevice } from '$api/types';
	import { parseAudioFrame, decodeBase64, pcmRMS, encodeMp3, PcmPlayer } from '$utils/media';
	import { autoSaveRecording } from '$utils/save';
	import Button from '$components/ui/Button.svelte';
	import Select from '$components/ui/Select.svelte';

	interface Props {
		deviceId: number;
		deviceHost?: string;
		source: 'mic' | 'output';
		initialInputs?: InputDevice[];
		initialOutputs?: OutputDevice[];
		compact?: boolean;
		autoRecord?: boolean;
		onSave?: (msg: string) => void;
	}

	let {
		deviceId,
		deviceHost = '',
		source,
		initialInputs = [],
		initialOutputs = [],
		compact = false,
		autoRecord = false,
		onSave
	}: Props = $props();

	let task: ReturnType<typeof bgTasks.begin> | undefined;
	let session: RemoteSession | null = null;
	let player: PcmPlayer | null = null;

	let liveInputs = $state<InputDevice[]>([]);
	let liveOutputs = $state<OutputDevice[]>([]);
	let selectedDevice = $state('');
	let sampleRate = $state(24000);
	let latencyMs = $state(80);
	let playLocally = $state(true);
	let listening = $state(false);
	let connecting = $state(false);
	let recording = $state(false);
	let vuLevel = $state(0);
	let status = $state('Ready');
	let wavChunks: Uint8Array[] = [];
	let wavRate = 24000;
	let lastVuAt = 0;

	const inputs = $derived(liveInputs.length > 0 ? liveInputs : initialInputs);
	const outputs = $derived(liveOutputs.length > 0 ? liveOutputs : initialOutputs);

	$effect(() => {
		if (autoRecord && listening && !recording) {
			wavChunks = [];
			wavRate = Number(sampleRate);
			recording = true;
			updateTask();
			status = 'Recording MP3...';
		} else if (!autoRecord && recording) {
			finishRecording();
		}
	});

	$effect(() => {
		if (selectedDevice === '' && source === 'output') {
			selectedDevice = 'all';
		}
	});

	const title = $derived(source === 'mic' ? 'Remote Mic' : 'System Audio');

	const deviceOptions = $derived.by(() => {
		const options = source === 'mic'
			? [{ value: '', label: 'Default Microphone' }]
			: [
				{ value: 'all', label: 'All Playback Outputs' },
				{ value: 'default', label: 'Default Playback Output' }
			];
		for (const item of source === 'mic' ? inputs : outputs) {
			options.push({ value: item.ID, label: item.Name + (item.Default ? ' (Default)' : '') });
		}
		return options;
	});

	function handleAudioChunk(pcm: Uint8Array, sr: number, ch: number, level: number) {
		if (playLocally) {
			if (!player) player = new PcmPlayer(sr);
			player.write(pcm, sr, ch);
		} else if (player) {
			stopPlayer();
		}
		if (recording) {
			wavRate = sr;
			wavChunks.push(pcm.slice());
		}
		const now = performance.now();
		if (now - lastVuAt >= 60) {
			lastVuAt = now;
			vuLevel = Math.min(100, Math.round(level * 250));
			task?.update({ progress: vuLevel / 100 });
		}
	}

	function stopPlayer() {
		player?.close();
		player = null;
	}

	function sendStart(s: RemoteSession) {
		s.send({
			kind: 'start',
			source,
			device: selectedDevice,
			sample_rate: Number(sampleRate),
			latency_ms: Number(latencyMs),
			binary: true
		});
	}

	async function startListen() {
		if (connecting || listening) return;
		const pending = bgTasks.begin({ kind: 'audio', label: 'Connecting to ' + title, onStop: () => stopListen() });
		task = pending;
		connecting = true;
		status = 'Connecting...';
		try {
			const s = await openSession(deviceId, 'audio');
			if (!pending.active) return s.close();
			session = s;
			if (playLocally) {
				player = new PcmPlayer(Number(sampleRate));
			}
			s.onBinary((buf) => {
				if (session !== s) return;
				const af = parseAudioFrame(buf);
				if (!af) return;
				handleAudioChunk(af.data, af.sampleRate, af.channels, af.level);
			});
			s.onMessage((msg) => {
				if (session !== s) return;
				if (msg.kind === 'list') {
					if (Array.isArray(msg.inputs)) liveInputs = msg.inputs as InputDevice[];
					if (Array.isArray(msg.outputs)) liveOutputs = msg.outputs as OutputDevice[];
				} else if (msg.kind === 'audio' && typeof msg.data === 'string') {
					const pcm = decodeBase64(msg.data);
					const sr = Number(msg.sample_rate) || Number(sampleRate);
					const ch = Number(msg.channels) || 1;
					const lvl = typeof msg.level === 'number' ? msg.level : pcmRMS(pcm);
					handleAudioChunk(pcm, sr, ch, lvl);
				} else if (msg.kind === 'error' && typeof msg.error === 'string') {
					status = msg.error;
					stopListen(false);
				}
			});
			s.onClose(() => {
				if (session === s) {
					session = null;
					stopListen(false);
					status = 'Disconnected';
				}
			});
			sendStart(s);
			listening = true;
			updateTask();
			status = source === 'mic' ? 'Listening to remote microphone' : 'Listening to system audio';
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
			stopListen(false);
		} finally {
			connecting = false;
		}
	}

	function updateTask() {
		const action = recording ? 'Recording ' : 'Listening to ';
		task?.update({ label: action + title + ' on ' + (deviceHost || deviceId) });
	}

	function stopListen(updateStatus = true) {
		task?.finish();
		task = undefined;
		if (session) {
			const old = session;
			session = null;
			old.send({ kind: 'stop' });
			old.close();
		}
		stopPlayer();
		listening = false;
		vuLevel = 0;
		if (recording) finishRecording();
		if (updateStatus) status = 'Stopped';
	}

	function restartIfListening() {
		if (!listening || !session) return;
		stopPlayer();
		if (playLocally) player = new PcmPlayer(Number(sampleRate));
		sendStart(session);
	}

	async function refreshDevices() {
		if (session) {
			session.send({ kind: 'list' });
			status = 'Refreshed audio devices';
			return;
		}
		try {
			const s = await openSession(deviceId, 'audio');
			await new Promise<void>((resolve) => {
				const t = setTimeout(resolve, 4000);
				s.onMessage((msg) => {
					if (msg.kind === 'list') {
						if (Array.isArray(msg.inputs)) liveInputs = msg.inputs as InputDevice[];
						if (Array.isArray(msg.outputs)) liveOutputs = msg.outputs as OutputDevice[];
						clearTimeout(t);
						resolve();
					}
				});
			});
			s.close();
			status = 'Refreshed audio devices';
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		}
	}

	function startRecording() {
		wavChunks = [];
		wavRate = Number(sampleRate);
		recording = true;
		updateTask();
		status = 'Recording MP3...';
		if (!listening) void startListen();
	}

	function finishRecording() {
		recording = false;
		updateTask();
		if (wavChunks.length > 0) {
			const blob = encodeMp3(wavChunks, wavRate, 1);
			const name = `${source}-${deviceHost || deviceId}-${Date.now()}.mp3`;
			void autoSaveRecording(blob, name, deviceHost || String(deviceId)).then((msg) => {
				status = msg;
				onSave?.(msg);
			});
		}
		wavChunks = [];
	}

	export function setAutoRecord(on: boolean) {
		if (on && !recording) startRecording();
		else if (!on && recording) finishRecording();
	}

	$effect(() => () => stopListen(false));
</script>

<div class="rounded-md border border-border bg-surface p-3.5 space-y-2.5">
	<div class="flex flex-wrap items-center justify-between gap-2">
		<div class="flex items-center gap-2 min-w-0">
			{#if source === 'mic'}
				<Mic class="h-4 w-4 text-primary shrink-0" />
			{:else}
				<Volume2 class="h-4 w-4 text-primary shrink-0" />
			{/if}
			<h3 class="text-xs font-semibold truncate">{title}</h3>
		</div>
		<div class="flex items-center gap-1.5 shrink-0">
			<Button size="sm" variant="ghost" onclick={refreshDevices} title="Refresh devices">
				<RefreshCw class="h-3.5 w-3.5" />
			</Button>
			<Button
				size="sm"
				variant={recording ? 'destructive' : 'secondary'}
				onclick={() => (recording ? finishRecording() : startRecording())}
			>
				<Circle class="h-3 w-3 fill-current" /> {recording ? 'Stop MP3' : 'Record'}
			</Button>
			{#if !listening}
				<Button size="sm" variant="default" onclick={startListen} disabled={connecting}>
					<Headphones class="h-3.5 w-3.5" /> {connecting ? '...' : 'Listen'}
				</Button>
			{:else}
				<Button size="sm" variant="destructive" onclick={() => stopListen(true)}>
					<Square class="h-3.5 w-3.5" /> Stop
				</Button>
			{/if}
		</div>
	</div>

	<div class={`grid gap-2 ${compact ? 'grid-cols-1' : 'grid-cols-1 sm:grid-cols-3'}`}>
		<Select bind:value={selectedDevice} onchange={restartIfListening} class={compact ? '' : 'sm:col-span-3'}>
			{#each deviceOptions as opt (opt.value)}
				<option value={opt.value}>{opt.label}</option>
			{/each}
		</Select>

		{#if !compact}
			<Select bind:value={sampleRate} onchange={restartIfListening}>
				<option value={16000}>16 kHz</option>
				<option value={24000}>24 kHz</option>
				<option value={48000}>48 kHz</option>
			</Select>

			<Select bind:value={latencyMs} onchange={restartIfListening}>
				<option value={40}>40 ms</option>
				<option value={80}>80 ms</option>
				<option value={160}>160 ms</option>
			</Select>

			<label class="inline-flex items-center gap-2 px-2 h-9 rounded-md border border-border bg-background text-xs cursor-pointer select-none">
				<input
					type="checkbox"
					bind:checked={playLocally}
					onchange={() => {
						if (!playLocally) stopPlayer();
					}}
					class="accent-primary"
				/>
				Play locally
			</label>
		{/if}
	</div>

	<div class="space-y-1">
		<div class="h-2 w-full rounded-full bg-surface-alt overflow-hidden">
			<div
				class="h-full bg-primary transition-colors duration-100 duration-75"
				style={`width: ${vuLevel}%`}
			></div>
		</div>
		<div class="flex items-center justify-between text-[11px] text-muted-foreground">
			<span class="truncate">{status}</span>
			{#if compact}
				<label class="inline-flex items-center gap-1 cursor-pointer select-none shrink-0 ml-2">
					<input
						type="checkbox"
						bind:checked={playLocally}
						onchange={() => {
							if (!playLocally) stopPlayer();
						}}
						class="accent-primary"
					/>
					Play
				</label>
			{/if}
		</div>
	</div>
</div>
