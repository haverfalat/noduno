<script lang="ts">
	import { untrack } from 'svelte';
	import { Play, Square, Camera, Video, RotateCw, RefreshCw } from 'lucide-svelte';
	import PreviewControls from './PreviewControls.svelte';
	import { openSession, type RemoteSession } from '$api/session';
	import {
		parseMediaFrame,
		drawMediaFrame,
		decodeBase64,
		createCanvasRecorder
	} from '$utils/media';
	import { autoSaveRecording } from '$utils/save';
	import Button from '$components/ui/Button.svelte';
	import Select from '$components/ui/Select.svelte';

	interface CamDevice {
		id: string;
		name: string;
		status: string;
		capabilities?: string[];
	}

	interface Props {
		deviceId: number;
		deviceHost?: string;
		compact?: boolean;
		autoRecord?: boolean;
		onSave?: (msg: string) => void;
	}

	let { deviceId, deviceHost = '', compact = false, autoRecord = false, onSave }: Props = $props();

	let session: RemoteSession | null = null;
	let zoom = $state(1);
	let savedNotice = $state('');
	let recorder: { stop: () => void } | null = null;

	let generation = 0;
	let connecting = $state(false);
	let connected = $state(false);
	let streaming = $state(false);
	let recording = $state(false);
	let autoRecording = false;
	let hasFrame = $state(false);
	let status = $state('Connecting to camera service...');
	let cameras = $state<CamDevice[]>([]);
	let selectedCam = $state('');
	let resolution = $state('1280x720');
	let fps = $state(30);
	let quality = $state(75);
	let rotAngle = $state(0);
	let drawBusy = false;

	let canvasEl = $state<HTMLCanvasElement | null>(null);

	const selectedCamObj = $derived(cameras.find((c) => c.id === selectedCam) ?? null);
	const deviceInfo = $derived.by(() => {
		if (!selectedCamObj) return cameras.length === 0 ? 'No cameras detected' : '';
		return selectedCamObj.status ? `${selectedCamObj.name} (${selectedCamObj.status})` : selectedCamObj.name;
	});

	function parseRes(): { width: number; height: number } {
		const [w, h] = resolution.split('x').map(Number);
		return { width: w || 1280, height: h || 720 };
	}

	function notify(msg: string) {
		status = msg;
		onSave?.(msg);
	}

	function sendStart() {
		if (!session || !selectedCam) return;
		const { width, height } = parseRes();
		session.send({
			kind: 'start',
			media_v2: true,
			device: selectedCam,
			width,
			height,
			fps: Number(fps),
			quality: Number(quality)
		});
	}

	function togglePreview() {
		if (streaming) {
			if (recording) setRecording(false);
			streaming = false;
			hasFrame = false;
			session?.send({ kind: 'stop' });
			status = 'Preview stopped';
			return;
		}
		if (!selectedCam && cameras.length > 0) {
			selectedCam = cameras[0].id;
		}
		if (!selectedCam) {
			status = 'No camera device available';
			return;
		}
		streaming = true;
		status = 'Starting camera...';
		sendStart();
	}

	function rotate() {
		rotAngle = (rotAngle + 90) % 360;
	}

	export function snapshot(): boolean {
		if (!canvasEl || !hasFrame) {
			notify('No camera frame available yet');
			return false;
		}
		canvasEl.toBlob((blob) => {
			if (!blob) return;
			const name = `camera-${deviceHost || deviceId}-${Date.now()}.png`;
			void autoSaveRecording(blob, name, deviceHost || String(deviceId)).then((msg) => {
				savedNotice = msg;
				onSave?.(msg);
			});
		}, 'image/png');
		return true;
	}

	export function setRecording(on: boolean) {
		if (on === recording) return;
		if (on) {
			if (!canvasEl || !hasFrame) {
				notify('Start camera preview before recording');
				return;
			}
			recorder = createCanvasRecorder(canvasEl, fps, `camera-${deviceHost || deviceId}`, (file, error) => {
				recording = false;
				autoRecording = false;
				recorder = null;
				if (file) {
					void autoSaveRecording(file.blob, file.name, deviceHost || String(deviceId))
						.then((msg) => {
							if (status === 'Saving recording...') status = streaming ? 'Streaming' : 'Connected';
							savedNotice = msg;
							onSave?.(msg);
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
			notify('Recording camera...');
		} else {
			notify('Saving recording...');
			recorder?.stop();
		}
	}

	async function connect() {
		if (connecting || session) return;
		const attempt = ++generation;
		connecting = true;
		status = 'Connecting to camera service...';
		try {
			const s = await openSession(deviceId, 'camera');
			if (generation !== attempt) { s.close(); return; }
			session = s;
			connected = true;
			status = 'Connected, Ready';

			s.onBinary(async (buf) => {
				if (!streaming || !canvasEl) return;
				const frame = parseMediaFrame(buf);
				if (!frame) return;
				if (drawBusy) {
					s.send({ kind: 'ack', seq: frame.seq });
					return;
				}
				drawBusy = true;
				try {
					const ok = await drawMediaFrame(canvasEl, frame, rotAngle);
					if (ok) hasFrame = true;
					s.send({ kind: 'ack', seq: frame.seq });
				} finally {
					drawBusy = false;
				}
			});

			s.onMessage(async (msg) => {
				if (msg.kind === 'list' && Array.isArray(msg.devices)) {
					cameras = msg.devices as CamDevice[];
					if (cameras.length > 0 && !cameras.some((c) => c.id === selectedCam)) {
						selectedCam = cameras[0].id;
					}
					if (streaming && selectedCam) sendStart();
				} else if (msg.kind === 'frame' && typeof msg.data === 'string' && msg.data.length > 0 && canvasEl) {
					if (!streaming) return;
					const ok = await drawMediaFrame(
						canvasEl,
						{
							format: 'jpeg',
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
						},
						rotAngle
					);
					if (ok) hasFrame = true;
				} else if (msg.kind === 'notice' && typeof msg.notice === 'string') {
					status = msg.notice;
				} else if (msg.kind === 'error' && typeof msg.error === 'string') {
					streaming = false;
					status = `Camera error: ${msg.error}`;
				}
			});

			s.onClose(() => {
				if (session === s) {
					session = null;
					connected = false;
					streaming = false;
					status = 'Disconnected';
				}
			});
		} catch (err) {
			if (generation !== attempt) return;
			status = err instanceof Error ? err.message : String(err);
			connected = false;
		} finally { if (generation === attempt) connecting = false; }
	}

	function disconnect() {
		generation++;
		connecting = false;
		if (recording) setRecording(false);
		if (session) {
			if (streaming) session.send({ kind: 'stop' });
			session.close();
			session = null;
		}
		connected = false;
		streaming = false;
	}

	$effect(() => {
		if (autoRecord && streaming && hasFrame && !recording) {
			autoRecording = true;
			untrack(() => setRecording(true));
		} else if (recording && ((autoRecording && !autoRecord) || !streaming)) {
			autoRecording = false;
			untrack(() => setRecording(false));
		}
	});

	let activeDeviceId = 0;
	$effect(() => {
		const id = deviceId;
		if (!id || id === activeDeviceId) return;
		activeDeviceId = id;
		untrack(() => {
			disconnect();
			void connect();
		});
		return () => {
			if (activeDeviceId === id) {
				activeDeviceId = 0;
				disconnect();
			}
		};
	});
</script>

<div class={`rounded-md border border-border bg-surface flex flex-col overflow-hidden ${compact ? 'h-[52vh]' : 'h-[78vh]'}`}>
	<div class="shrink-0 border-b border-border px-2.5 py-2 space-y-1.5">
		<div class="flex flex-wrap items-center gap-1.5">
			<Select
				bind:value={selectedCam}
				onchange={() => {
					if (streaming) sendStart();
				}}
				class="w-auto min-w-40"
			>
				{#if cameras.length === 0}
					<option value="">No cameras</option>
				{:else}
					{#each cameras as c (c.id)}
						<option value={c.id}>{c.name || c.id} [{c.status || 'ready'}]</option>
					{/each}
				{/if}
			</Select>

			<Select
				bind:value={resolution}
				onchange={() => {
					if (streaming) sendStart();
				}}
				class="w-auto"
			>
				<option value="1920x1080">1920x1080 (1080p)</option>
				<option value="1280x720">1280x720 (720p)</option>
				<option value="640x480">640x480 (480p)</option>
				<option value="352x288">352x288 (Low)</option>
			</Select>

			<Select
				bind:value={fps}
				onchange={() => {
					if (streaming) sendStart();
				}}
				class="w-auto"
			>
				<option value={5}>5 FPS</option>
				<option value={10}>10 FPS</option>
				<option value={15}>15 FPS</option>
				<option value={24}>24 FPS</option>
				<option value={30}>30 FPS</option>
				<option value={60}>60 FPS</option>
			</Select>

			<Select
				bind:value={quality}
				onchange={() => {
					if (streaming) sendStart();
				}}
				class="w-auto"
			>
				<option value={50}>50%</option>
				<option value={75}>75%</option>
				<option value={90}>90%</option>
			</Select>

			{#if !streaming}
				<Button size="sm" variant="default" onclick={togglePreview} disabled={!connected || cameras.length === 0}>
					<Play class="h-3.5 w-3.5" /> Start preview
				</Button>
			{:else}
				<Button size="sm" variant="destructive" onclick={togglePreview}>
					<Square class="h-3.5 w-3.5" /> Stop preview
				</Button>
			{/if}

			<Button size="sm" variant="secondary" onclick={rotate} title="Rotate camera preview">
				<RotateCw class="h-3.5 w-3.5" /> {rotAngle}°
			</Button>

			<Button size="sm" variant="secondary" onclick={snapshot} disabled={!hasFrame}>
				<Camera class="h-3.5 w-3.5" /> Photo
			</Button>

			<Button
				size="sm"
				variant={recording ? 'destructive' : 'secondary'}
				onclick={() => setRecording(!recording)}
				disabled={!hasFrame && !recording}
			>
				<Video class="h-3.5 w-3.5" /> {recording ? 'Stop Rec' : 'Record'}
			</Button>

			<Button
				size="sm"
				variant="ghost"
				onclick={() => (connected ? session?.send({ kind: 'list' }) : void connect())}
				disabled={connecting}
				title="Refresh cameras"
				class="ml-auto"
			>
				<RefreshCw class="h-3.5 w-3.5" /> Refresh
			</Button>
		</div>
	</div>

	<div class="flex-1 min-h-0 bg-black overflow-auto"><div class="relative flex items-center justify-center" style:width={zoom*100+"%"} style:height={zoom*100+"%"}>
		<canvas bind:this={canvasEl} class="max-h-full max-w-full object-contain"></canvas>
		{#if !hasFrame}
			<div class="absolute inset-0 flex items-center justify-center pointer-events-none">
				<span class="text-xs text-muted-foreground bg-black/60 px-3 py-1.5 rounded">
					{streaming ? 'Waiting for camera frames...' : 'Click Start preview to stream camera'}
				</span>
			</div>
		{/if}
	</div>

	</div>
	<PreviewControls bind:zoom {savedNotice} />
	<div class="shrink-0 h-8 border-t border-border px-3 text-xs text-muted-foreground flex items-center truncate">
		<span class="truncate">{status}</span>
	</div>
</div>
