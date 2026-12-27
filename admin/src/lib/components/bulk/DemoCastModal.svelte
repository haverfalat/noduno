<script lang="ts">
	import { Cast } from 'lucide-svelte';
	import { openSession, type RemoteSession } from '$api/session';
	import type { Device } from '$api/types';
	import { encodeMediaFrame } from '$utils/media';
	import { isTauriDesktop, tauriInvoke } from '$utils/windows';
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
	let busy = $state(false);
	let status = $state('Ready to cast your screen to selected online devices.');

	const nativeCap = isTauriDesktop();
	let monitors = $state<MonitorOption[]>([]);
	let selectedMonitor = $state(0);

	const onlineTargets = $derived(targets.filter((d) => d.Online));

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

	async function startCast() {
		if (busy || !onlineTargets.length) return;
		busy = true;
		try {
			await runCast(onlineTargets, mode, fps, quality, maxWidth, selectedMonitor);
		} finally {
			busy = false;
		}
	}

	async function runCast(devices: Device[], mode: string, fps: number, quality: number, maxWidth: number, selectedMonitor: number) {
		let displayStream: MediaStream | null = null;
		let videoEl: HTMLVideoElement | null = null;
		let canvasEl: HTMLCanvasElement | null = null;
		const sessions = new Map<RemoteSession, string>();
		const pending = new Set<RemoteSession>();
		let timer: ReturnType<typeof setInterval> | undefined;
		let seq = 0;
		let frameBusy = false;
		let paused = false;
		const task = bgTasks.begin({ kind: 'cast', label: 'Starting screen cast', onStop: stopCast });

		function stopCast() {
			task.finish();
			clearInterval(timer);
			for (const s of [...pending, ...sessions.keys()]) {
				s.send({ id: String(Date.now()), op: 'demo.stop' });
				s.close();
			}
			sessions.clear();
			pending.clear();
			displayStream?.getTracks().forEach(t => t.stop());
		}

		function sync() {
			const target = sessions.size === 1 ? [...sessions.values()][0] : sessions.size + ' devices';
			task.update({
				label: 'Screen cast to ' + target + ' (' + fps + ' FPS)',
				paused,
				onPause: () => { paused = !paused; sync(); }
			});
		}

		async function connect(dev: Device) {
			const s = await openSession(dev.ID, 'sysmgmt');
			if (!task.active) return s.close();
			const id = crypto.randomUUID?.() ?? String(Date.now() + dev.ID);
			pending.add(s);
			const ok = await new Promise<boolean>((resolve) => {
				const done = (success: boolean) => {
					clearTimeout(timeout);
					off();
					offClose();
					resolve(success);
				};
				const timeout = setTimeout(() => done(false), 8000);
				const offClose = s.onClose(() => done(false));
				const off = s.onMessage(msg => {
					if (!msg.id || msg.id === id) done(!msg.error);
				});
				s.send({ id, op: 'demo.start', demo: { mode, title: 'Remote' } });
			});
			pending.delete(s);
			if (!ok || !task.active) return s.close();
			sessions.set(s, dev.Host);
			s.onClose(() => {
				sessions.delete(s);
				if (!timer) return;
				if (sessions.size) sync();
				else stopCast();
			});
		}

		try {
			if (!nativeCap) {
				if (!navigator.mediaDevices?.getDisplayMedia) {
					throw new Error('Screen Cast requires HTTPS or localhost.');
				}
				status = 'Choose screen or window to share...';
				displayStream = await navigator.mediaDevices.getDisplayMedia({
					video: { frameRate: { ideal: Number(fps), max: 60 } },
					audio: false
				});
				if (!task.active) return stopCast();
				displayStream.getVideoTracks()[0]?.addEventListener('ended', () => stopCast());
				videoEl = document.createElement('video');
				videoEl.srcObject = displayStream;
				videoEl.muted = true;
				await videoEl.play();
				canvasEl = document.createElement('canvas');
			}

			if (!task.active) return;
			status = 'Connecting to ' + devices.length + ' device(s)...';
			await Promise.allSettled(devices.map(connect));
			if (!task.active) return;
			if (!sessions.size) throw new Error('Could not open a screen viewer on any target.');
			sync();
			status = 'Ready to start another cast.';
			onclose();

			const intervalMs = Math.max(16, Math.round(1000 / Number(fps)));
			timer = setInterval(async () => {
				if (paused || frameBusy || !task.active) return;
				frameBusy = true;
				try {
					if (nativeCap) {
						const raw = await tauriInvoke<ArrayBuffer>('capture_monitor_jpeg', {
							monitorIdx: Number(selectedMonitor),
							maxWidth: Number(maxWidth),
							quality: Number(quality)
						});
						if (!raw || raw.byteLength <= 8 || paused || !task.active) return;
						const view = new DataView(raw);
						const w = view.getUint32(0, true);
						const h = view.getUint32(4, true);
						const jpeg = new Uint8Array(raw, 8);
						seq++;
						const packet = encodeMediaFrame(jpeg, w, h, seq);
						for (const s of sessions.keys()) s.sendBinary(packet);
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
						if (!blob || paused || !task.active) return;
						const jpeg = new Uint8Array(await blob.arrayBuffer());
						seq++;
						const packet = encodeMediaFrame(jpeg, w, h, seq);
						for (const s of sessions.keys()) s.sendBinary(packet);
					}
				} catch {
					stopCast();
				} finally {
					frameBusy = false;
				}
			}, intervalMs);
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
			stopCast();
		}
	}
</script>

<Modal bind:open title={`Screen Cast (${onlineTargets.length} online target${onlineTargets.length === 1 ? '' : 's'})`} widthClass="max-w-xl" {onclose}>
	<div class="space-y-4">
		<div class="space-y-1.5">
			<div class="text-xs font-semibold">Display Mode</div>
			<label class="flex items-center gap-2 text-xs">
				<input type="radio" bind:group={mode} value="fullscreen" disabled={busy} class="accent-primary" />
				Fullscreen (Locked: disables local mouse & keyboard)
			</label>
			<label class="flex items-center gap-2 text-xs">
				<input type="radio" bind:group={mode} value="window" disabled={busy} class="accent-primary" />
				Windowed (Unlocked: viewers can watch in a window)
			</label>
		</div>

		{#if nativeCap && monitors.length > 0}
			<label class="block space-y-1 text-xs">
				<span class="block text-muted-foreground">Display</span>
				<Select bind:value={selectedMonitor} disabled={busy} class="w-full">
					{#each monitors as m (m.index)}
						<option value={m.index}>{m.label}</option>
					{/each}
				</Select>
			</label>
		{/if}

		<div class="grid grid-cols-3 gap-2">
			<label class="block space-y-1 text-xs">
				<span class="block text-muted-foreground">FPS</span>
				<Select bind:value={fps} disabled={busy} class="w-full">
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
		<Button variant="ghost" onclick={onclose}>Close</Button>
		<Button variant="default" onclick={startCast} disabled={busy || !onlineTargets.length}>
			<Cast class="h-3.5 w-3.5" /> {busy ? 'Starting...' : 'Start Casting'}
		</Button>
	{/snippet}
</Modal>
