<script lang="ts">
	import { Cast, Play, Pause, Square } from 'lucide-svelte';
	import { openSession, type RemoteSession } from '$api/session';
	import type { Device } from '$api/types';
	import { encodeMediaFrame } from '$utils/media';
	import { isTauriDesktop } from '$utils/windows';
	import { bgTasks } from '$stores/bgTasks.svelte';
	import Button from '$components/ui/Button.svelte';
	import Select from '$components/ui/Select.svelte';
	import Modal from '$components/ui/Modal.svelte';

	interface Props {
		open: boolean;
		targets: Device[];
		onclose: () => void;
	}

	interface MonitorOption {
		index: number;
		label: string;
	}

	let { open = $bindable(), targets, onclose }: Props = $props();

	let mode = $state<'fullscreen' | 'window'>('fullscreen');
	let fps = $state(30);
	let quality = $state(82);
	let maxWidth = $state(1920);
	let casting = $state(false);
	let paused = $state(false);
	let status = $state('Ready to cast your screen to selected online devices.');

	const nativeCap = isTauriDesktop();
	let monitors = $state<MonitorOption[]>([]);
	let selectedMonitor = $state(0);

	let displayStream: MediaStream | null = null;
	let videoEl: HTMLVideoElement | null = null;
	let canvasEl: HTMLCanvasElement | null = null;
	let sessions: RemoteSession[] = [];
	let timer: ReturnType<typeof setInterval> | null = null;
	let seq = 0;
	let frameBusy = false;

	const onlineTargets = $derived(targets.filter((d) => d.Online));

	function tauriInvoke<T>(cmd: string, args?: Record<string, unknown>): Promise<T> {
		const inv = (window as unknown as { __TAURI_INTERNALS__?: { invoke?: (c: string, a?: unknown) => Promise<T> } })
			.__TAURI_INTERNALS__?.invoke;
		if (!inv) return Promise.reject(new Error('Tauri invoke unavailable'));
		return inv(cmd, args);
	}

	$effect(() => {
		if (open && nativeCap) {
			void tauriInvoke<MonitorOption[]>('list_monitors')
				.then((list) => {
					monitors = list ?? [];
					if (monitors.length > 0 && !monitors.some((m) => m.index === selectedMonitor)) {
						selectedMonitor = monitors[0].index;
					}
				})
				.catch(() => (monitors = []));
		}
	});

	async function openTargetSessions(): Promise<RemoteSession[]> {
		const opened: RemoteSession[] = [];
		await Promise.all(
			onlineTargets.map(async (dev) => {
				try {
					const s = await openSession(dev.ID, 'sysmgmt');
					const id = crypto.randomUUID ? crypto.randomUUID() : String(Date.now() + dev.ID);
					const ok = await new Promise<boolean>((resolve) => {
						const t = setTimeout(() => resolve(false), 8000);
						const off = s.onMessage((msg) => {
							if (msg.id && msg.id !== id) return;
							clearTimeout(t);
							off();
							resolve(!msg.error);
						});
						s.send({ id, op: 'demo.start', demo: { mode, title: 'Remote' } });
					});
					if (ok) opened.push(s);
					else s.close();
				} catch {
					// skip unreachable device
				}
			})
		);
		return opened;
	}

	async function startCast() {
		stopCast();
		if (onlineTargets.length === 0) {
			status = 'Select at least one online device.';
			return;
		}
		try {
			if (!nativeCap) {
				if (!navigator.mediaDevices?.getDisplayMedia) {
					status = 'Screen Cast requires HTTPS or localhost.';
					return;
				}
				status = 'Choose screen or window to share...';
				displayStream = await navigator.mediaDevices.getDisplayMedia({
					video: { frameRate: { ideal: Number(fps), max: 60 } },
					audio: false
				});
				displayStream.getVideoTracks()[0]?.addEventListener('ended', () => stopCast());
				videoEl = document.createElement('video');
				videoEl.srcObject = displayStream;
				videoEl.muted = true;
				await videoEl.play();
				canvasEl = document.createElement('canvas');
			}

			status = `Connecting to ${onlineTargets.length} device(s)...`;
			const opened = await openTargetSessions();
			if (opened.length === 0) {
				stopCast();
				status = 'Failed to open Remote screen viewer on any target device.';
				return;
			}

			sessions = opened;
			casting = true;
			paused = false;
			seq = 0;
			const syncBg = (lbl: string) => {
				bgTasks.upsert({
					id: 'cast:screen',
					kind: 'cast',
					label: lbl,
					paused,
					onPause: () => {
						paused = !paused;
						syncBg(paused ? `Screen Cast paused (${sessions.length} device(s))` : `Casting ${mode} (${fps} FPS) to ${sessions.length} device(s)`);
					},
					onStop: () => stopCast()
				});
			};
			status = `Casting ${mode} (${fps} FPS) to ${sessions.length} device(s) in background`;
			syncBg(status);
			onclose();

			const intervalMs = Math.max(16, Math.round(1000 / Number(fps)));
			timer = setInterval(async () => {
				if (paused || frameBusy || !casting) return;
				frameBusy = true;
				try {
					if (nativeCap) {
						const raw = await tauriInvoke<ArrayBuffer>('capture_monitor_jpeg', {
							monitorIdx: Number(selectedMonitor),
							maxWidth: Number(maxWidth),
							quality: Number(quality)
						});
						if (!raw || raw.byteLength <= 8 || !casting) return;
						const view = new DataView(raw);
						const w = view.getUint32(0, true);
						const h = view.getUint32(4, true);
						const jpeg = new Uint8Array(raw, 8);
						seq++;
						const packet = encodeMediaFrame(jpeg, w, h, seq);
						for (const s of sessions) s.sendBinary(packet);
						if (seq % Number(fps) === 0) {
							status = `Casting ${mode} (${fps} FPS, ${Math.round(jpeg.byteLength / 1024)} KB/frame) to ${sessions.length} device(s)`;
							syncBg(status);
						}
					} else {
						if (!videoEl || !canvasEl || videoEl.videoWidth === 0) return;
						let w = videoEl.videoWidth;
						let h = videoEl.videoHeight;
						const mw = Number(maxWidth);
						if (mw > 0 && w > mw) {
							h = Math.max(1, Math.round((h * mw) / w));
							w = mw;
						}
						if (canvasEl.width !== w || canvasEl.height !== h) {
							canvasEl.width = w;
							canvasEl.height = h;
						}
						const ctx = canvasEl.getContext('2d');
						if (!ctx) return;
						ctx.drawImage(videoEl, 0, 0, w, h);
						const blob = await new Promise<Blob | null>((r) =>
							canvasEl?.toBlob(r, 'image/jpeg', Math.max(0.2, Math.min(1, Number(quality) / 100)))
						);
						if (!blob || !casting) return;
						const jpeg = new Uint8Array(await blob.arrayBuffer());
						seq++;
						const packet = encodeMediaFrame(jpeg, w, h, seq);
						for (const s of sessions) s.sendBinary(packet);
					}
				} finally {
					frameBusy = false;
				}
			}, intervalMs);
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
			stopCast();
		}
	}

	function stopCast() {
		if (timer) {
			clearInterval(timer);
			timer = null;
		}
		for (const s of sessions) {
			s.send({ id: String(Date.now()), op: 'demo.stop' });
			s.close();
		}
		sessions = [];
		if (displayStream) {
			for (const t of displayStream.getTracks()) t.stop();
			displayStream = null;
		}
		videoEl = null;
		canvasEl = null;
		casting = false;
		paused = false;
		bgTasks.remove('cast:screen');
	}
</script>

<Modal bind:open title={`Screen Cast (${onlineTargets.length} online target${onlineTargets.length === 1 ? '' : 's'})`} widthClass="max-w-xl" {onclose}>
	<div class="space-y-4">
		<div class="space-y-1.5">
			<div class="text-xs font-semibold">Display Mode</div>
			<label class="flex items-center gap-2 text-xs">
				<input type="radio" bind:group={mode} value="fullscreen" disabled={casting} class="accent-primary" />
				Fullscreen (Locked: disables local mouse & keyboard)
			</label>
			<label class="flex items-center gap-2 text-xs">
				<input type="radio" bind:group={mode} value="window" disabled={casting} class="accent-primary" />
				Windowed (Unlocked: viewers can watch in a window)
			</label>
		</div>

		{#if nativeCap && monitors.length > 0}
			<label class="block space-y-1 text-xs">
				<span class="block text-muted-foreground">Display</span>
				<Select bind:value={selectedMonitor} disabled={casting} class="w-full">
					{#each monitors as m (m.index)}
						<option value={m.index}>{m.label}</option>
					{/each}
				</Select>
			</label>
		{/if}

		<div class="grid grid-cols-3 gap-2">
			<label class="block space-y-1 text-xs">
				<span class="block text-muted-foreground">FPS</span>
				<Select bind:value={fps} disabled={casting} class="w-full">
					<option value={10}>10 FPS</option>
					<option value={15}>15 FPS</option>
					<option value={30}>30 FPS</option>
					<option value={60}>60 FPS</option>
				</Select>
			</label>
			<label class="block space-y-1 text-xs">
				<span class="block text-muted-foreground">Quality</span>
				<Select bind:value={quality} class="w-full">
					<option value={45}>Low (45%)</option>
					<option value={65}>Balanced (65%)</option>
					<option value={82}>High (82%)</option>
					<option value={92}>Ultra (92%)</option>
					<option value={98}>Crisp (98%)</option>
				</Select>
			</label>
			<label class="block space-y-1 text-xs">
				<span class="block text-muted-foreground">Resolution</span>
				<Select bind:value={maxWidth} class="w-full">
					<option value={1920}>Auto (1920px)</option>
					<option value={2560}>QHD (2560px)</option>
					<option value={0}>Native (Full Res)</option>
					<option value={1280}>HD (1280px)</option>
					<option value={960}>Compact (960px)</option>
				</Select>
			</label>
		</div>

		<div class="rounded-[4px] border border-border bg-surface-alt/50 px-3 py-2 text-xs text-muted-foreground">
			{status}
		</div>
	</div>

	{#snippet footer()}
		{#if casting}
			<Button variant="destructive" onclick={stopCast}><Square class="h-3.5 w-3.5" /> Stop Casting</Button>
			<Button variant="secondary" onclick={() => (paused = !paused)}>
				{#if paused}
					<Play class="h-3.5 w-3.5" /> Resume
				{:else}
					<Pause class="h-3.5 w-3.5" /> Pause
				{/if}
			</Button>
		{:else}
			<Button variant="ghost" onclick={onclose}>Cancel</Button>
			<Button variant="default" onclick={startCast} disabled={onlineTargets.length === 0}>
				<Cast class="h-3.5 w-3.5" /> Start Casting
			</Button>
		{/if}
	{/snippet}
</Modal>
