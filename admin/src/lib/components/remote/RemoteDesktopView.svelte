<script lang="ts">
	import PreviewControls from './PreviewControls.svelte';
	import { openSession, openRawPortForwardSocket, type PortForwardChannel, type RemoteSession } from '$api/session';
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
	import Button from '$components/ui/Button.svelte';
	import Input from '$components/ui/Input.svelte';
	import Select from '$components/ui/Select.svelte';
	import { Camera, Video, SlidersHorizontal, Minimize2, Keyboard } from 'lucide-svelte';
	import { SCREEN_PRESETS, mapBrowserKey, formatDisplayLabel } from './screenPresets';

	type ProtocolMode = 'native' | 'rdp' | 'vnc';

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
		defaultUsername?: string;
		initialProtocol?: ProtocolMode;
		compact?: boolean;
		showSysAudio?: boolean;
		autoRecord?: boolean;
		onSave?: (msg: string) => void;
	}

	let {
		deviceId,
		deviceHost = '',
		defaultUsername = '',
		initialProtocol = 'native',
		compact = false,
		showSysAudio = true,
		autoRecord = false,
		onSave
	}: Props = $props();

	let protocol = $state<ProtocolMode>(untrack(() => initialProtocol));
	let session: RemoteSession | null = null;
	let audioSession: RemoteSession | null = null;
	let audioPlayer: PcmPlayer | null = null;
	let vncClient: import('@novnc/novnc').default | null = null;
	let vncWs: PortForwardChannel | null = null;

	let zoom = $state(1);
	let panX = $state(0);
	let panY = $state(0);
	let savedNotice = $state('');
	let savedNoticeTimer: ReturnType<typeof setTimeout> | null = null;
	let recorder: { stop: () => void } | null = null;
	let frameQueue: FrameQueue | null = null;
	let h264Decoder: H264CanvasDecoder | null = null;
	const h264Supported = isH264WebCodecsSupported();

	let generation = 0;
	let settings = $state(false);
	let connected = $state(false);
	let connecting = $state(false);
	let status = $state('Connecting to display...');
	let authError = $state('');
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
	let autoRecording = false;
	let hasFrame = $state(false);
	let frameCount = 0;
	let lastFpsAt = 0;
	let liveFps = $state(0);

	// Minimal credentials for RDP / VNC (no IP/port/domain/external clutter).
	let rdpUsername = $state('');
	let rdpPassword = $state('');
	let vncPort = $state(5900);
	let vncPassword = $state('');

	let canvasEl = $state<HTMLCanvasElement | null>(null);
	let vncHostEl = $state<HTMLDivElement | null>(null);
	let containerEl = $state<HTMLDivElement | null>(null);
	let isFullscreen = $state(false);
	let fsHudVisible = $state(false);

	$effect(() => {
		if (typeof document === 'undefined') return;
		const onFsChange = () => {
			isFullscreen = document.fullscreenElement === containerEl;
			if (!isFullscreen) fsHudVisible = false;
		};
		document.addEventListener('fullscreenchange', onFsChange);
		return () => document.removeEventListener('fullscreenchange', onFsChange);
	});

	$effect(() => {
		if (autoRecord && connected && hasFrame && !recording) {
			autoRecording = true;
			untrack(() => setRecording(true));
		} else if (recording && ((autoRecording && !autoRecord) || !connected)) {
			autoRecording = false;
			untrack(() => setRecording(false));
		}
	});

	$effect(() => {
		if (vncClient) {
			vncClient.viewOnly = !controlOn;
			vncClient.scaleViewport = !actualSize;
		}
	});

	function activeCanvas(): HTMLCanvasElement | null {
		if (protocol === 'vnc') {
			return vncHostEl?.querySelector('canvas') ?? null;
		}
		return canvasEl;
	}

	function sendConfig() {
		if (protocol === 'rdp') {
			session?.send({ kind: 'config', quality: Number(quality) });
			return;
		}
		if (protocol !== 'native') return;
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
		fps = p.fps;
		quality = p.quality;
		scale = p.scale;
		compression = p.compression;
		sendConfig();
	}

	function notify(msg: string) {
		status = msg;
		onSave?.(msg);
	}

	function showSaved(msg: string) {
		if (protocol === 'vnc') {
			status = msg;
		} else {
			savedNotice = msg;
			if (savedNoticeTimer) clearTimeout(savedNoticeTimer);
			savedNoticeTimer = setTimeout(() => {
				savedNotice = '';
			}, 6000);
		}
		onSave?.(msg);
	}

	export function snapshot(): boolean {
		const target = activeCanvas();
		if (!target || !hasFrame) {
			notify('No screen frame available yet');
			return false;
		}
		target.toBlob((blob) => {
			if (!blob) return;
			const prefix = protocol === 'native' ? 'screen' : protocol;
			const name = `${prefix}-${deviceHost || deviceId}-${Date.now()}.png`;
			void autoSaveRecording(blob, name, deviceHost || String(deviceId)).then((msg) => {
				showSaved(msg);
			});
		}, 'image/png');
		return true;
	}

	export function setRecording(on: boolean) {
		if (on === recording) return;
		if (on) {
			const target = activeCanvas();
			if (!target || !hasFrame) {
				notify('Wait for video frame before recording');
				return;
			}
			const prefix = protocol === 'native' ? 'screen' : protocol;
			recorder = createCanvasRecorder(target, protocol === 'native' ? fps : 30, `${prefix}-${deviceHost || deviceId}`, (file, error) => {
				recording = false;
				autoRecording = false;
				recorder = null;
				if (file) {
					void autoSaveRecording(file.blob, file.name, deviceHost || String(deviceId))
						.then((msg) => {
							if (status === 'Saving recording...') status = connected ? 'Connected' : '';
							showSaved(msg);
						})
						.catch((err) => {
							notify(`Save failed: ${err instanceof Error ? err.message : String(err)}`);
						});
				} else {
					notify(error || 'Recording failed');
				}
			});
			if (!recorder) {
				notify('Video recorder unavailable');
				return;
			}
			recording = true;
			notify('Recording screen...');
		} else {
			notify('Saving recording...');
			recorder?.stop();
		}
	}

	function stopSysAudio() {
		sysAudioOn = false;
		audioSession?.close();
		audioSession = null;
		audioPlayer?.close();
		audioPlayer = null;
	}

	async function toggleSysAudio() {
		if (sysAudioOn) {
			stopSysAudio();
			return;
		}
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

	function bumpFps() {
		hasFrame = true;
		frameCount++;
		const now = performance.now();
		if (now - lastFpsAt >= 1000) {
			liveFps = Math.round((frameCount * 1000) / (now - lastFpsAt));
			frameCount = 0;
			lastFpsAt = now;
		}
	}

	async function connectNative() {
		if (connecting || session) return;
		disconnect();
		const attempt = generation;
		connecting = true;
		authError = '';
		status = 'Connecting to display...';
		hasFrame = false;
		frameCount = 0;
		lastFpsAt = performance.now();
		liveFps = 0;
		try {
			const s = await openSession(deviceId, 'screen');
			if (generation !== attempt) {
				s.close();
				return;
			}
			session = s;
			connected = true;
			status = `Connected (${deviceHost || `#${deviceId}`})`;

			h264Decoder = new H264CanvasDecoder(
				() => canvasEl,
				bumpFps,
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
					else bumpFps();
				} catch {
					s.send({ kind: 'keyframe' });
				}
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
						width: Number(msg.width) || 0,
						height: Number(msg.height) || 0,
						seq: Number(msg.seq) || 0,
						patch: false,
						x: 0,
						y: 0,
						captureUs: 0,
						encodeUs: 0,
						dropped: 0,
						data: decodeBase64(msg.data)
					});
					if (ok) hasFrame = true;
					s.send({ kind: 'ack', seq: Number(msg.seq) || 0 });
				} else if (msg.kind === 'clipboard' && typeof msg.clipboard === 'string' && syncClipboard) {
					await navigator.clipboard.writeText(msg.clipboard).catch(() => {});
				} else if (msg.kind === 'error' && typeof msg.error === 'string') {
					status = `Screen error: ${msg.error}`;
				}
			});

			s.onClose(() => {
				if (session === s) {
					connected = false;
					session = null;
					status = 'Disconnected';
				}
			});
			sendConfig();
		} catch (err) {
			if (generation !== attempt) return;
			status = err instanceof Error ? err.message : String(err);
			connected = false;
		} finally {
			if (generation === attempt) connecting = false;
		}
	}

	async function connectRdp() {
		if (connecting || session) return;
		if (!rdpUsername.trim()) {
			authError = 'Enter a Windows username to sign in.';
			return;
		}
		disconnect();
		const attempt = generation;
		connecting = true;
		authError = '';
		status = 'Signing in via RDP...';
		hasFrame = false;
		frameCount = 0;
		lastFpsAt = performance.now();
		liveFps = 0;
		try {
			const s = await openSession(deviceId, 'rdp');
			if (generation !== attempt) {
				s.close();
				return;
			}
			session = s;

			frameQueue = new FrameQueue(async (frame) => {
				if (!canvasEl) return;
				try {
					const ok = await drawMediaFrame(canvasEl, frame);
					if (ok) bumpFps();
				} catch {
					// ignore single frame glitch
				}
			});

			s.onBinary((buf) => {
				const frame = parseMediaFrame(buf);
				if (frame) frameQueue?.push(frame);
			});

			s.onMessage(async (msg) => {
				if (msg.kind === 'ready') {
					connected = true;
					connecting = false;
					authError = '';
					status = `RDP connected (${msg.width || 1440}x${msg.height || 900})`;
					canvasEl?.focus();
				} else if (msg.kind === 'clipboard' && typeof msg.clipboard === 'string' && syncClipboard) {
					await navigator.clipboard.writeText(msg.clipboard).catch(() => {});
				} else if (msg.kind === 'error' && typeof msg.error === 'string') {
					authError = msg.error;
					status = msg.error;
					connected = false;
					connecting = false;
					s.close();
				}
			});

			s.onClose(() => {
				if (session === s) {
					connected = false;
					connecting = false;
					session = null;
					if (!authError) status = 'RDP disconnected';
				}
			});

			const rect = containerEl?.getBoundingClientRect();
			const w = Math.max(800, Math.min(1920, Math.round((rect?.width || 1440) / 8) * 8));
			const h = Math.max(600, Math.min(1080, Math.round((rect?.height || 900) / 8) * 8));
			s.send({
				kind: 'connect',
				username: rdpUsername.trim(),
				password: rdpPassword,
				width: w,
				height: h,
				quality: Number(quality) || 78
			});
		} catch (err) {
			if (generation !== attempt) return;
			const msg = err instanceof Error ? err.message : String(err);
			authError = msg;
			status = msg;
			connected = false;
			connecting = false;
		}
	}

	async function connectVnc() {
		if (connecting || vncClient || !vncHostEl) return;
		disconnect();
		const attempt = generation;
		connecting = true;
		authError = '';
		status = 'Connecting via VNC...';
		hasFrame = false;
		try {
			const port = Math.max(1, Math.min(65535, Number(vncPort) || 5900));
			const [{ default: RFB }, ws] = await Promise.all([
				import('@novnc/novnc'),
				openRawPortForwardSocket(deviceId, '127.0.0.1', port)
			]);
			if (generation !== attempt) {
				ws.close();
				return;
			}
			vncWs = ws;
			vncHostEl.innerHTML = '';
			const client = new RFB(vncHostEl, ws as unknown as WebSocket, {
				credentials: vncPassword ? { password: vncPassword } : undefined
			});
			client.viewOnly = !controlOn;
			client.scaleViewport = !actualSize;
			client.background = '#000000';

			client.addEventListener('connect', () => {
				connected = true;
				connecting = false;
				hasFrame = true;
				authError = '';
				status = 'VNC connected';
			});
			client.addEventListener('disconnect', (ev: Event) => {
				const detail = (ev as CustomEvent<{ clean?: boolean }>).detail;
				connected = false;
				connecting = false;
				hasFrame = false;
				if (!authError) status = detail?.clean ? 'VNC disconnected' : 'VNC connection lost';
				vncClient = null;
				vncWs = null;
			});
			client.addEventListener('credentialsrequired', async () => {
				const pw = await promptDialog('VNC server requires a password:', '', 'VNC Authentication');
				if (pw !== null) {
					vncPassword = pw;
					client.sendCredentials({ password: pw });
				} else {
					disconnect();
				}
			});
			client.addEventListener('securityfailure', (ev: Event) => {
				const detail = (ev as CustomEvent<{ reason?: string }>).detail;
				authError = detail?.reason || 'VNC authentication failed';
				status = authError;
			});
			vncClient = client;
		} catch (err) {
			if (generation !== attempt) return;
			const msg = err instanceof Error ? err.message : String(err);
			authError = msg;
			status = msg;
			connected = false;
			connecting = false;
		}
	}

	function connect() {
		if (protocol === 'rdp') void connectRdp();
		else if (protocol === 'vnc') void connectVnc();
		else void connectNative();
	}

	function disconnect() {
		generation++;
		connecting = false;
		if (recording) setRecording(false);
		stopSysAudio();
		frameQueue?.close();
		frameQueue = null;
		h264Decoder?.close();
		h264Decoder = null;
		if (session) {
			session.close();
			session = null;
		}
		try {
			vncClient?.disconnect();
		} catch {
			// ignore
		}
		try {
			vncWs?.close();
		} catch {
			// ignore
		}
		vncClient = null;
		vncWs = null;
		connected = false;
		hasFrame = false;
	}

	function switchProtocol(next: ProtocolMode) {
		if (next === protocol) return;
		disconnect();
		protocol = next;
		authError = '';
		if (next === 'native') {
			void connectNative();
		} else if (next === 'rdp') {
			status = 'Enter Windows credentials to sign in via RDP.';
		} else {
			status = 'Click Connect to start a VNC session.';
		}
	}

	async function pasteClipboard() {
		let text = '';
		try {
			text = await navigator.clipboard.readText();
		} catch {
			text = (await promptDialog('Paste text to send to remote clipboard:', '', 'Send Clipboard')) ?? '';
		}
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
		if (!connected || !controlOn || protocol === 'vnc') return;
		const now = performance.now();
		if (now - lastMove < 12) return;
		lastMove = now;
		session?.send({ kind: 'mouse', display: Number(selectedDisplay), action: 'move', ...coords(e) });
	}

	function onMouseBtn(e: MouseEvent, action: 'down' | 'up') {
		if (!connected || !controlOn || protocol === 'vnc') return;
		e.preventDefault();
		if (action === 'down') canvasEl?.focus();
		session?.send({ kind: 'mouse', display: Number(selectedDisplay), action, ...coords(e), button: btnName(e.button) });
	}

	function onWheel(e: WheelEvent) {
		if (!connected || !controlOn || protocol === 'vnc') return;
		e.preventDefault();
		const dy = e.deltaY !== 0 ? -Math.sign(e.deltaY) * Math.max(1, Math.min(5, Math.abs(e.deltaY) / 100)) : 0;
		const dx = e.deltaX !== 0 ? Math.sign(e.deltaX) * Math.max(1, Math.min(5, Math.abs(e.deltaX) / 100)) : 0;
		session?.send({ kind: 'scroll', display: Number(selectedDisplay), ...coords(e), dx, dy });
	}

	function onKeyDown(e: KeyboardEvent) {
		if (!connected || !controlOn || protocol === 'vnc') return;
		e.preventDefault();
		const mapped = mapBrowserKey(e);
		if (mapped) session?.send({ kind: 'key', ...mapped });
	}

	function handleShortcut(item: { key: string; modifiers?: string[] }) {
		if (protocol === 'vnc') {
			vncClient?.sendCtrlAltDel();
			return;
		}
		session?.send({ kind: 'key', action: 'key', key: item.key, modifiers: item.modifiers ?? [] });
		canvasEl?.focus();
	}

	let activeDeviceId = 0;
	$effect(() => {
		const id = deviceId;
		if (!id || id === activeDeviceId) return;
		activeDeviceId = id;
		untrack(() => {
			disconnect();
			if (protocol === 'native') void connectNative();
		});
		return () => {
			if (activeDeviceId === id) {
				activeDeviceId = 0;
				disconnect();
			}
		};
	});
</script>

<div bind:this={containerEl} class={`relative flex flex-col overflow-hidden ${isFullscreen ? 'bg-black h-screen w-screen rounded-none border-0' : `rounded-md border border-border bg-surface ${compact ? 'h-[52dvh]' : 'h-[78dvh]'}`}`}>
	{#if isFullscreen}
		<!-- Top-edge hover trigger for exclusive fullscreen floating HUD -->
		<div
			class="fixed top-0 left-0 right-0 h-3 z-40"
			role="presentation"
			onmouseenter={() => (fsHudVisible = true)}
		></div>
		{#if fsHudVisible}
			<div
				class="fixed top-2 left-1/2 -translate-x-1/2 z-50 flex items-center gap-1.5 rounded-full border border-border/80 bg-surface/95 backdrop-blur px-3 py-1 shadow-lg text-xs"
				role="toolbar"
				tabindex="-1"
				onmouseleave={() => (fsHudVisible = false)}
			>
				<span class="font-medium text-foreground mr-1">{deviceHost || `#${deviceId}`}</span>
				{#if hasFrame && canvasEl}
					<span class="text-[11px] text-muted-foreground tabular-nums mr-1">{liveFps} FPS</span>
				{/if}
				<Button size="sm" variant="ghost" onclick={() => handleShortcut({ key: 'Delete', modifiers: ['ctrl', 'alt'] })} title="Send Ctrl+Alt+Del">
					<Keyboard class="h-3.5 w-3.5" /> Ctrl+Alt+Del
				</Button>
				<Button size="sm" variant="ghost" onclick={snapshot} disabled={!hasFrame} title="Screenshot">
					<Camera class="h-3.5 w-3.5" />
				</Button>
				<Button size="sm" variant={recording ? 'destructive' : 'ghost'} onclick={() => setRecording(!recording)} disabled={!hasFrame && !recording} title={recording ? 'Stop recording' : 'Record'}>
					<Video class="h-3.5 w-3.5" />
				</Button>
				<Button size="sm" variant="secondary" onclick={() => void document.exitFullscreen?.()} title="Exit Fullscreen">
					<Minimize2 class="h-3.5 w-3.5" /> Exit
				</Button>
			</div>
		{/if}
	{:else}
	<div class="md:hidden shrink-0 border-b border-border bg-surface px-2 py-1.5 flex items-center gap-1.5 overflow-x-auto">
		{#if !compact}
			<Select
				value={protocol}
				onchange={(e) => switchProtocol((e.target as HTMLSelectElement).value as ProtocolMode)}
				aria-label="Remote protocol"
				class="w-auto min-w-20 text-xs"
			>
				<option value="native">Native</option>
				<option value="rdp">RDP</option>
				<option value="vnc">VNC</option>
			</Select>
		{/if}
		{#if protocol === 'native' && displays.length > 1}
			<Select
				bind:value={selectedDisplay}
				onchange={sendConfig}
				aria-label="Display"
				class="w-auto min-w-28 text-xs"
			>
				{#each displays as d, idx (d.id)}
					<option value={d.id}>{formatDisplayLabel(idx, d)}</option>
				{/each}
			</Select>
		{/if}
		<Button size="sm" variant="secondary" onclick={snapshot} disabled={!hasFrame} title="Screenshot">
			<Camera class="h-3.5 w-3.5" />
		</Button>
		<Button size="sm" variant={recording ? 'destructive' : 'secondary'} onclick={() => setRecording(!recording)} disabled={!hasFrame && !recording} title={recording ? 'Stop recording' : 'Record'}>
			<Video class="h-3.5 w-3.5" />
		</Button>
		<Button
			size="sm"
			variant={settings ? 'default' : 'outline'}
			class="ml-auto shrink-0"
			aria-expanded={settings}
			onclick={() => (settings = !settings)}
		>
			<SlidersHorizontal class="h-3.5 w-3.5" /> {settings ? 'Hide' : 'Controls'}
		</Button>
	</div>
	<div class={settings ? 'overflow-auto max-h-[44dvh] shrink-0 md:contents' : 'hidden md:contents'}>
		<ScreenToolbar
			{protocol}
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
			onProtocolChange={switchProtocol}
			onConnect={connect}
			onDisconnect={disconnect}
			onPreset={applyPreset}
			onConfig={sendConfig}
			onRefreshDisplays={() => session?.send({ kind: 'displays' })}
			onPasteClipboard={pasteClipboard}
			onToggleSysAudio={toggleSysAudio}
			onShortcut={handleShortcut}
			onSnapshot={snapshot}
			onToggleRecord={() => setRecording(!recording)}
			onFullscreen={() => {
				if (containerEl) {
					if (document.fullscreenElement) void document.exitFullscreen();
					else if (containerEl.requestFullscreen)
						void containerEl.requestFullscreen().catch(() => notify('Fullscreen unavailable'));
					else notify('Fullscreen unavailable');
				}
			}}
		/>
	</div>
	{/if}

	{#if protocol === 'vnc'}
		<div class="relative flex-1 min-h-0 bg-black overflow-hidden">
			<div bind:this={vncHostEl} class="w-full h-full"></div>
			{#if !connected}
				<div class="absolute inset-0 flex items-center justify-center bg-black/80 p-4">
					<form
						class="w-full max-w-xs rounded-md border border-border bg-surface p-4 space-y-3 text-xs"
						onsubmit={(e) => {
							e.preventDefault();
							void connectVnc();
						}}
					>
						<div class="font-semibold text-sm">VNC Sign In</div>
						<Input type="number" bind:value={vncPort} min={1} max={65535} placeholder="Port (5900)" aria-label="VNC port" />
						<Input type="password" bind:value={vncPassword} placeholder="VNC password (optional)" autocomplete="off" />
						{#if authError}
							<div class="text-destructive">{authError}</div>
						{/if}
						<Button type="submit" variant="default" class="w-full" disabled={connecting}>
							{connecting ? 'Connecting...' : 'Connect'}
						</Button>
					</form>
				</div>
			{/if}
		</div>
	{:else}
		<Touchpad
			canvas={canvasEl}
			enabled={connected && hasFrame && controlOn}
			bind:zoom
			bind:panX
			bind:panY
			send={(frame) => session?.send({ display: Number(selectedDisplay), ...frame })}
		>
			<div data-screen-viewport class="flex-1 min-w-0 min-h-0 overflow-hidden bg-black relative">
				<div
					style:transform={`translate3d(${panX}px, ${panY}px, 0) scale(${zoom})`}
					style:transform-origin="0 0"
					class={`w-full h-full will-change-transform relative ${actualSize ? 'overflow-auto' : 'flex items-center justify-center overflow-hidden'}`}
				>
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
					{#if protocol === 'rdp' && !connected}
						<div class="absolute inset-0 flex items-center justify-center bg-black/85 p-4 z-10">
							<form
								class="w-full max-w-xs rounded-md border border-border bg-surface p-4 space-y-3 text-xs"
								onsubmit={(e) => {
									e.preventDefault();
									void connectRdp();
								}}
							>
								<div class="font-semibold text-sm">RDP Sign In</div>
								<Input bind:value={rdpUsername} placeholder="Username" autocomplete="username" />
								<Input type="password" bind:value={rdpPassword} placeholder="Password" autocomplete="current-password" />
								{#if authError}
									<div class="text-destructive break-words">{authError}</div>
								{/if}
								<Button type="submit" variant="default" class="w-full" disabled={connecting}>
									{connecting ? 'Signing in...' : 'Connect'}
								</Button>
							</form>
						</div>
					{:else if !hasFrame}
						<div class="absolute inset-0 flex items-center justify-center pointer-events-none">
							<span class="text-xs text-muted-foreground bg-black/60 px-3 py-1.5 rounded">{status}</span>
						</div>
					{/if}
				</div>
			</div>
		</Touchpad>
	{/if}

	{#if !isFullscreen}
		{#if protocol !== 'vnc'}
			<PreviewControls bind:zoom {savedNotice} />
		{/if}
		<div class="shrink-0 h-8 border-t border-border px-3 text-xs text-muted-foreground flex items-center justify-between gap-2 tabular-nums">
			<span class="truncate">{status}</span>
			<span class="shrink-0">
				{#if protocol === 'vnc'}
					VNC
				{:else if hasFrame && canvasEl}
					{canvasEl.width}x{canvasEl.height}, {liveFps} FPS, {protocol === 'rdp' ? 'RDP' : compression.toUpperCase()}
				{/if}
			</span>
		</div>
	{/if}
</div>
