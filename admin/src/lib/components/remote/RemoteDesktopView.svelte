<script lang="ts">
	import PreviewControls from './PreviewControls.svelte';
	import { openSession, type RemoteSession } from '$api/session';
	import { promptDialog } from '$stores/dialog.svelte';
	import {
		parseMediaFrame,
		parseAudioFrame,
		drawMediaFrame,
		decodeBase64,
		createCanvasRecorder,
		PcmPlayer,
		FrameQueue
	} from '$utils/media';
	import { autoSaveRecording } from '$utils/save';
	import { H264CanvasDecoder, isH264WebCodecsSupported } from '$lib/media/h264';
	import { untrack } from 'svelte';
	import Touchpad from './Touchpad.svelte';
	import ScreenToolbar from './ScreenToolbar.svelte';
	import { SCREEN_PRESETS, mapBrowserKey } from './screenPresets';

	interface DisplayInfo {
		id: number;
		name: string;
		width: number;
		height: number;
		primary: boolean;
	}

	interface Props {
		deviceId: number;
		deviceHost?: string;
		compact?: boolean;
		showSysAudio?: boolean;
		onSave?: (msg: string) => void;
	}

	let { deviceId, deviceHost = '', compact = false, showSysAudio = true, onSave }: Props = $props();

	let session: RemoteSession | null = null;
	let audioSession: RemoteSession | null = null;
	let audioPlayer: PcmPlayer | null = null;
	let zoom = $state(1);
	let savedNotice = $state('');
	let recorder: { stop: () => void } | null = null;
	let frameQueue: FrameQueue | null = null;
	let h264Decoder: H264CanvasDecoder | null = null;
	const h264Supported = isH264WebCodecsSupported();

	let generation = 0;
	let settings = $state(false);
	let connected = $state(false);
	let connecting = $state(false);
	let status = $state('Connecting to display...');
	let displays = $state<DisplayInfo[]>([]);
	let selectedDisplay = $state(0);
	let layout = $state('single');
	let preset = $state('Balanced');
	let fps = $state(30);
	let quality = $state(75);
	let scale = $state(0.75);
	let compression = $state<'jpeg' | 'png' | 'h264'>('jpeg');
	let actualSize = $state(false);
	let controlOn = $state(true);
	let syncClipboard = $state(false);
	let sysAudioOn = $state(false);
	let recording = $state(false);
	let hasFrame = $state(false);
	let frameCount = 0;
	let lastFpsAt = 0;
	let liveFps = $state(0);

	let canvasEl = $state<HTMLCanvasElement | null>(null);
	let containerEl = $state<HTMLDivElement | null>(null);

	function sendConfig() {
		session?.send({
			kind: 'config',
			media_v2: true,
			tiles: true,
			display: Number(selectedDisplay),
			layout,
			fps: Number(fps),
			quality: Number(quality),
			scale: Number(scale),
			compression,
			sync_clipboard: syncClipboard
		});
	}

	function applyPreset(name: string) {
		preset = name;
		const p = SCREEN_PRESETS.find((x) => x.name === name);
		if (!p) return;
		fps = p.fps; quality = p.quality; scale = p.scale; compression = p.compression;
		sendConfig();
	}

	function notify(msg: string) {
		status = msg;
		onSave?.(msg);
	}

	export function snapshot(): boolean {
		if (!canvasEl || !hasFrame) { notify('No screen frame available yet'); return false; }
		canvasEl.toBlob((blob) => {
			if (!blob) return;
			const name = `screen-${deviceHost || deviceId}-${Date.now()}.png`;
			void autoSaveRecording(blob, name, deviceHost || String(deviceId)).then((msg) => {
				savedNotice = msg;
				notify(msg);
			});
		}, 'image/png');
		return true;
	}

	export function setRecording(on: boolean) {
		if (on === recording) return;
		if (on) {
			if (!canvasEl || !hasFrame) { notify('Wait for video frame before recording'); return; }
			recorder = createCanvasRecorder(canvasEl, fps, `screen-${deviceHost || deviceId}`, (file, error) => {
				recording = false;
				recorder = null;
				if (file) {
					void autoSaveRecording(file.blob, file.name, deviceHost || String(deviceId)).then((msg) => {
						savedNotice = msg;
						notify(msg);
					});
				} else {
					notify(error || 'Recording failed');
				}
			});
			if (!recorder) { notify('Video recorder unavailable'); return; }
			recording = true;
			notify('Recording screen...');
		} else {
			recorder?.stop();
			notify('Saving recording...');
		}
	}

	function stopSysAudio() {
		sysAudioOn = false;
		audioSession?.close(); audioSession = null;
		audioPlayer?.close(); audioPlayer = null;
	}

	async function toggleSysAudio() {
		if (sysAudioOn) { stopSysAudio(); return; }
		sysAudioOn = true;
		try {
			const rate = 24000;
			audioPlayer = new PcmPlayer(rate);
			audioSession = await openSession(deviceId, 'audio');
			audioSession.onBinary((buf) => {
				const af = parseAudioFrame(buf);
				if (af && audioPlayer) audioPlayer.write(af.data, af.sampleRate, af.channels);
			});
			audioSession.onMessage((msg) => {
				if (msg.kind === 'audio' && typeof msg.data === 'string' && audioPlayer) {
					audioPlayer.write(decodeBase64(msg.data), Number(msg.sample_rate) || rate, Number(msg.channels) || 1);
				} else if (msg.kind === 'error' && typeof msg.error === 'string') {
					notify(`System audio: ${msg.error}`);
					stopSysAudio();
				}
			});
			audioSession.onClose(() => stopSysAudio());
			audioSession.send({ kind: 'start', source: 'output', device: 'all', sample_rate: rate, latency_ms: 80, binary: true });
		} catch (err) {
			notify(`System audio error: ${err instanceof Error ? err.message : String(err)}`);
			stopSysAudio();
		}
	}

	async function connect() {
		if (connecting || session) return;
		disconnect();
		const attempt = generation;
		connecting = true;
		status = 'Connecting to display...';
		hasFrame = false; frameCount = 0; lastFpsAt = performance.now(); liveFps = 0;
		try {
			const s = await openSession(deviceId, 'screen');
			if (generation !== attempt) { s.close(); return; }
			session = s;
			connected = true;
			status = `Connected (${deviceHost || `#${deviceId}`})`;

			h264Decoder = new H264CanvasDecoder(
				() => canvasEl,
				() => {
					hasFrame = true;
					frameCount++;
					const now = performance.now();
					if (now - lastFpsAt >= 1000) {
						liveFps = Math.round((frameCount * 1000) / (now - lastFpsAt));
						frameCount = 0;
						lastFpsAt = now;
					}
				},
				() => s.send({ kind: 'keyframe' })
			);

			frameQueue = new FrameQueue(async (frame) => {
				if (!canvasEl) return;
				if (frame.format === 'h264') {
					h264Decoder?.decode(frame);
					return;
				}
				try {
					const ok = await drawMediaFrame(canvasEl, frame);
					if (!ok) s.send({ kind: 'keyframe' });
					else {
						hasFrame = true;
						frameCount++;
						const now = performance.now();
						if (now - lastFpsAt >= 1000) {
							liveFps = Math.round((frameCount * 1000) / (now - lastFpsAt));
							frameCount = 0; lastFpsAt = now;
						}
					}
				} catch { s.send({ kind: 'keyframe' }); }
			});

			s.onBinary((buf) => {
				const frame = parseMediaFrame(buf);
				if (!frame) return;
				if ((frameQueue?.pending ?? 0) <= 3) s.send({ kind: 'ack', seq: frame.seq });
				frameQueue?.push(frame);
			});

			s.onMessage(async (msg) => {
				if (msg.kind === 'displays' && Array.isArray(msg.displays)) {
					displays = msg.displays as DisplayInfo[];
					if (displays.length <= 1) layout = 'single';
					if (typeof msg.display === 'number' && displays.some((d) => d.id === msg.display)) selectedDisplay = msg.display;
					else if (displays.length > 0 && !displays.some((d) => d.id === selectedDisplay)) {
						selectedDisplay = (displays.find((d) => d.primary) ?? displays[0]).id;
					}
					sendConfig();
				} else if (msg.kind === 'frame' && typeof msg.data === 'string' && msg.data.length > 0 && canvasEl) {
					const ok = await drawMediaFrame(canvasEl, {
						format: msg.format === 'png' ? 'png' : 'jpeg',
						width: Number(msg.width) || 0, height: Number(msg.height) || 0, seq: Number(msg.seq) || 0,
						patch: false, x: 0, y: 0, captureUs: 0, encodeUs: 0, dropped: 0, data: decodeBase64(msg.data)
					});
					if (ok) hasFrame = true;
					s.send({ kind: 'ack', seq: Number(msg.seq) || 0 });
				} else if (msg.kind === 'clipboard' && typeof msg.clipboard === 'string' && syncClipboard) {
					await navigator.clipboard.writeText(msg.clipboard).catch(() => {});
				} else if (msg.kind === 'error' && typeof msg.error === 'string') {
					status = `Screen error: ${msg.error}`;
				}
			});

			s.onClose(() => { if (session === s) { connected = false; session = null; status = 'Disconnected'; } });
			sendConfig();
		} catch (err) {
			if (generation !== attempt) return;
			status = err instanceof Error ? err.message : String(err);
			connected = false;
		} finally {
			if (generation === attempt) connecting = false;
		}
	}

	function disconnect() {
		generation++;
		connecting = false;
		if (recording) setRecording(false);
		stopSysAudio();
		frameQueue?.close(); frameQueue = null;
		h264Decoder?.close(); h264Decoder = null;
		if (session) { session.close(); session = null; }
		connected = false;
	}

	async function pasteClipboard() {
		let text = '';
		try { text = await navigator.clipboard.readText(); } catch { text = (await promptDialog('Paste text to send to remote clipboard:', '', 'Send Clipboard')) ?? ''; }
		if (!text) return;
		session?.send({ kind: 'clipboard', clipboard: text });
		status = `Sent ${text.length} chars to remote clipboard`;
	}

	function coords(e: MouseEvent) {
		if (!canvasEl) return { x: 0, y: 0 };
		const r = canvasEl.getBoundingClientRect();
		return {
			x: Math.max(0, Math.min(1, (e.clientX - r.left) / Math.max(1, r.width))),
			y: Math.max(0, Math.min(1, (e.clientY - r.top) / Math.max(1, r.height)))
		};
	}

	const btnName = (b: number) => (b === 2 ? 'right' : b === 1 ? 'middle' : 'left');
	let lastMove = 0;

	function onMouseMove(e: MouseEvent) {
		if (!connected || !controlOn) return;
		const now = performance.now();
		if (now - lastMove < 12) return;
		lastMove = now;
		session?.send({ kind: 'mouse', display: Number(selectedDisplay), action: 'move', ...coords(e) });
	}

	function onMouseBtn(e: MouseEvent, action: 'down' | 'up') {
		if (!connected || !controlOn) return;
		e.preventDefault();
		if (action === 'down') canvasEl?.focus();
		session?.send({ kind: 'mouse', display: Number(selectedDisplay), action, ...coords(e), button: btnName(e.button) });
	}

	function onWheel(e: WheelEvent) {
		if (!connected || !controlOn) return;
		e.preventDefault();
		const dy = e.deltaY !== 0 ? -Math.sign(e.deltaY) * Math.max(1, Math.min(5, Math.abs(e.deltaY) / 100)) : 0;
		const dx = e.deltaX !== 0 ? Math.sign(e.deltaX) * Math.max(1, Math.min(5, Math.abs(e.deltaX) / 100)) : 0;
		session?.send({ kind: 'scroll', display: Number(selectedDisplay), ...coords(e), dx, dy });
	}

	function onKeyDown(e: KeyboardEvent) {
		if (!connected || !controlOn) return;
		e.preventDefault();
		const mapped = mapBrowserKey(e);
		if (mapped) session?.send({ kind: 'key', ...mapped });
	}

	$effect(() => {
		if (deviceId) untrack(() => void connect());
		return () => disconnect();
	});
</script>

<div bind:this={containerEl} class={`rounded-md border border-border bg-surface flex flex-col overflow-hidden ${compact ? 'h-[52dvh]' : 'h-[78dvh]'}`}>
	<button type="button" class="md:hidden shrink-0 text-left px-3 border-b" aria-expanded={settings} onclick={() => settings = !settings}>{settings ? 'Hide display controls' : 'Display controls'}</button>
	<div class={settings ? 'overflow-auto max-h-[32dvh] shrink-0 md:contents' : 'hidden md:contents'}>
	<ScreenToolbar
		{connected}
		{connecting}
		{compact}
		{showSysAudio}
		{displays}
		bind:selectedDisplay
		bind:layout
		{preset}
		bind:fps
		bind:quality
		bind:scale
		bind:compression
		{h264Supported}
		bind:actualSize
		bind:controlOn
		bind:syncClipboard
		{sysAudioOn}
		{recording}
		{hasFrame}
		onConnect={connect}
		onDisconnect={disconnect}
		onPreset={applyPreset}
		onConfig={sendConfig}
		onRefreshDisplays={() => session?.send({ kind: 'displays' })}
		onPasteClipboard={pasteClipboard}
		onToggleSysAudio={toggleSysAudio}
		onShortcut={(item) => { session?.send({ kind: 'key', action: 'key', key: item.key, modifiers: item.modifiers ?? [] }); canvasEl?.focus(); }}
		onSnapshot={snapshot}
		onToggleRecord={() => setRecording(!recording)}
		onFullscreen={() => { if (containerEl) { if (document.fullscreenElement) void document.exitFullscreen(); else if (containerEl.requestFullscreen) void containerEl.requestFullscreen().catch(() => notify('Fullscreen unavailable')); else notify('Fullscreen unavailable'); } }}
	/>

	</div>
	<Touchpad canvas={canvasEl} enabled={connected && hasFrame && controlOn} bind:zoom send={(frame) => session?.send({ display: Number(selectedDisplay), ...frame })}>
	<div data-screen-viewport class="flex-1 min-w-0 min-h-0 overflow-auto bg-black"><div style:width={zoom*100+"%"} style:height={zoom*100+"%"} class={`relative ${actualSize ? 'overflow-auto' : 'flex items-center justify-center overflow-hidden'}`}>
		<canvas
			bind:this={canvasEl}
			tabindex="0"
			onmousemove={onMouseMove}
			onmousedown={(e) => onMouseBtn(e, 'down')}
			onmouseup={(e) => onMouseBtn(e, 'up')}
			onwheel={onWheel}
			onkeydown={onKeyDown}
			oncontextmenu={(e) => e.preventDefault()}
			class={`outline-none ${controlOn ? 'cursor-crosshair' : 'cursor-default'} ${actualSize ? '' : 'max-h-full max-w-full object-contain'}`}
		></canvas>
		{#if !hasFrame}
			<div class="absolute inset-0 flex items-center justify-center pointer-events-none">
				<span class="text-xs text-muted-foreground bg-black/60 px-3 py-1.5 rounded">{status}</span>
			</div>
		{/if}
	</div>

	</div>
	</Touchpad>
	<PreviewControls bind:zoom {savedNotice} />
	<div class="shrink-0 h-8 border-t border-border px-3 text-xs text-muted-foreground flex items-center justify-between gap-2 tabular-nums">
		<span class="truncate">{status}</span>
		<span class="shrink-0">{#if hasFrame && canvasEl}{canvasEl.width}x{canvasEl.height}, {liveFps} FPS, {compression.toUpperCase()}{/if}</span>
	</div>
</div>
