<script lang="ts">
	import { onDestroy } from 'svelte';
	import { Monitor, Play, Square, ExternalLink, Maximize2, Keyboard, Info, Copy } from 'lucide-svelte';
	import { auth } from '$stores/auth.svelte';
	import { isTauriDesktop, tauriInvoke, listenTauriEvent } from '$utils/windows';
	import { domCodeToScancode } from '$utils/scancodes';
	import Button from '$components/ui/Button.svelte';
	import Input from '$components/ui/Input.svelte';
	import Select from '$components/ui/Select.svelte';

	interface Props {
		deviceId: number;
		defaultUsername?: string;
	}

	let { deviceId, defaultUsername = '' }: Props = $props();

	const desktop = isTauriDesktop();
	let remoteHost = $state('127.0.0.1');
	let remotePort = $state(3389);
	let username = $state('');
	let password = $state('');
	let domain = $state('');
	let resolution = $state('1440x900');

	let connState = $state<'idle' | 'connecting' | 'connected' | 'error'>('idle');
	let status = $state('');
	let sessionKey = $state('');
	let desktopWidth = $state(1440);
	let desktopHeight = $state(900);
	let externalTunnel = $state<{ tunnel_key: string; local_port: number; target: string; launcher: string } | null>(null);

	let stageEl = $state<HTMLDivElement | null>(null);
	let canvasEl = $state<HTMLCanvasElement | null>(null);
	let unlistenFrame: (() => void) | null = null;
	let unlistenStatus: (() => void) | null = null;
	let lastMoveSent = 0;
	let decodingFrame = false;
	const activeScancodes = new Set<number>();
	const activeUnicode = new Map<string, string>();

	$effect(() => {
		if (!username && defaultUsername) username = defaultUsername;
	});

	async function drawJpegFrame(w: number, h: number, b64: string) {
		if (!canvasEl || decodingFrame) return;
		decodingFrame = true;
		try {
			if (canvasEl.width !== w || canvasEl.height !== h) {
				canvasEl.width = w;
				canvasEl.height = h;
				desktopWidth = w;
				desktopHeight = h;
			}
			const raw = atob(b64);
			const bytes = new Uint8Array(raw.length);
			for (let i = 0; i < raw.length; i++) bytes[i] = raw.charCodeAt(i);
			const blob = new Blob([bytes], { type: 'image/jpeg' });
			const bmp = await createImageBitmap(blob);
			const ctx = canvasEl.getContext('2d');
			ctx?.drawImage(bmp, 0, 0, w, h);
			bmp.close();
		} catch {
			// ignore single frame decode glitch
		} finally {
			decodingFrame = false;
		}
	}

	async function attachListeners() {
		detachListeners();
		unlistenFrame = await listenTauriEvent<{
			session_key: string;
			width: number;
			height: number;
			jpeg_b64: string;
		}>('rdp-frame', (ev) => {
			if (ev.session_key !== sessionKey) return;
			void drawJpegFrame(ev.width, ev.height, ev.jpeg_b64);
		});
		unlistenStatus = await listenTauriEvent<{
			session_key: string;
			state: string;
			width: number;
			height: number;
			message: string;
		}>('rdp-status', (ev) => {
			if (ev.session_key !== sessionKey) return;
			status = ev.message;
			if (ev.width > 0 && ev.height > 0) {
				desktopWidth = ev.width;
				desktopHeight = ev.height;
			}
			if (ev.state === 'connected') {
				connState = 'connected';
				canvasEl?.focus();
			} else if (ev.state === 'connecting') {
				connState = 'connecting';
			} else if (ev.state === 'error') {
				connState = 'error';
				sessionKey = '';
			} else if (ev.state === 'disconnected') {
				connState = 'idle';
				sessionKey = '';
			}
		});
	}

	function detachListeners() {
		unlistenFrame?.();
		unlistenFrame = null;
		unlistenStatus?.();
		unlistenStatus = null;
	}

	async function connectInApp() {
		if (!desktop) return;
		connState = 'connecting';
		status = 'Opening audited RDP tunnel...';
		try {
			const [w, h] = resolution.split('x').map((n) => Number(n) || 0);
			const reqW = w || 1440;
			const reqH = h || 900;
			sessionKey = `rdp-inapp:${deviceId}`;
			await attachListeners();
			const info = await tauriInvoke<{
				session_key: string;
				local_port: number;
				target: string;
				width: number;
				height: number;
			}>('start_embedded_rdp', {
				server: auth.server,
				token: auth.token,
				deviceId,
				remoteHost: remoteHost.trim() || '127.0.0.1',
				remotePort: Number(remotePort) || 3389,
				username: username.trim(),
				password,
				domain: domain.trim(),
				width: reqW,
				height: reqH
			});
			sessionKey = info.session_key;
			desktopWidth = info.width;
			desktopHeight = info.height;
		} catch (err) {
			connState = 'error';
			sessionKey = '';
			status = err instanceof Error ? err.message : String(err);
		}
	}

	async function disconnectInApp() {
		const key = sessionKey;
		sessionKey = '';
		connState = 'idle';
		if (key) {
			await tauriInvoke('stop_embedded_rdp', { sessionKey: key }).catch(() => {});
		}
		detachListeners();
		status = 'Disconnected.';
	}

	async function launchExternal() {
		if (!desktop) return;
		status = 'Opening external RDP tunnel...';
		try {
			const [w, h] = resolution.split('x').map((n) => Number(n) || 0);
			const res = await tauriInvoke<{
				tunnel_key: string;
				local_port: number;
				target: string;
				launcher: string;
			}>('launch_rdp', {
				server: auth.server,
				token: auth.token,
				deviceId,
				remoteHost: remoteHost.trim() || '127.0.0.1',
				remotePort: Number(remotePort) || 3389,
				username: username.trim(),
				domain: domain.trim(),
				fullscreen: false,
				width: w || 1440,
				height: h || 900
			});
			externalTunnel = res;
			status = `External RDP tunnel active on 127.0.0.1:${res.local_port} -> ${res.target} (${res.launcher})`;
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		}
	}

	async function closeExternal() {
		if (!externalTunnel) return;
		await tauriInvoke('stop_tunnel', { key: externalTunnel.tunnel_key }).catch(() => {});
		externalTunnel = null;
		status = 'External RDP tunnel closed.';
	}

	async function copyExternalAddress() {
		if (!externalTunnel) return;
		const addr = `127.0.0.1:${externalTunnel.local_port}`;
		await navigator.clipboard.writeText(addr).catch(() => {});
		status = `Copied ${addr}`;
	}

	function mapCoords(e: MouseEvent): { x: number; y: number } | null {
		if (!canvasEl) return null;
		const rect = canvasEl.getBoundingClientRect();
		if (rect.width <= 0 || rect.height <= 0) return null;
		const x = Math.round(((e.clientX - rect.left) / rect.width) * desktopWidth);
		const y = Math.round(((e.clientY - rect.top) / rect.height) * desktopHeight);
		return {
			x: Math.max(0, Math.min(desktopWidth - 1, x)),
			y: Math.max(0, Math.min(desktopHeight - 1, y))
		};
	}

	function sendInput(payload: Record<string, unknown>) {
		if (!sessionKey || connState !== 'connected') return;
		void tauriInvoke('rdp_send_input', { sessionKey, ...payload }).catch(() => {});
	}

	function onMouseMove(e: MouseEvent) {
		const now = performance.now();
		if (now - lastMoveSent < 16) return;
		lastMoveSent = now;
		const pt = mapCoords(e);
		if (pt) sendInput({ kind: 'mousemove', x: pt.x, y: pt.y });
	}

	function onMouseDown(e: MouseEvent) {
		e.preventDefault();
		canvasEl?.focus();
		const pt = mapCoords(e);
		if (pt) sendInput({ kind: 'mousemove', x: pt.x, y: pt.y });
		sendInput({ kind: 'mousebutton', button: e.button, pressed: true });
	}

	function onMouseUp(e: MouseEvent) {
		e.preventDefault();
		sendInput({ kind: 'mousebutton', button: e.button, pressed: false });
	}

	function onWheel(e: WheelEvent) {
		e.preventDefault();
		const vertical = Math.abs(e.deltaY) >= Math.abs(e.deltaX);
		const raw = vertical ? -e.deltaY : e.deltaX;
		const delta = Math.max(-120, Math.min(120, Math.sign(raw) * 120));
		if (delta !== 0) {
			sendInput({ kind: 'wheel', vertical, delta });
		}
	}

	function releaseModifiersForUnicode() {
		// Release Ctrl/Alt if held (e.g. AltGr on European/Hungarian layouts) so Windows accepts Unicode input.
		for (const sc of [0x001d, 0xe01d, 0x0038, 0xe038]) {
			if (activeScancodes.delete(sc)) {
				sendInput({ kind: 'key', scancode: sc, pressed: false });
			}
		}
	}

	function releaseAllKeys() {
		for (const sc of activeScancodes) {
			sendInput({ kind: 'key', scancode: sc, pressed: false });
		}
		activeScancodes.clear();
		for (const ch of activeUnicode.values()) {
			sendInput({ kind: 'unicode', text: ch, pressed: false });
		}
		activeUnicode.clear();
	}

	function onKey(e: KeyboardEvent, pressed: boolean) {
		if (connState !== 'connected') return;
		if (e.isComposing || e.key === 'Process' || e.key === 'Dead') return;
		e.preventDefault();
		e.stopPropagation();

		if (!pressed) {
			const prevChar = activeUnicode.get(e.code);
			if (prevChar !== undefined) {
				activeUnicode.delete(e.code);
				sendInput({ kind: 'unicode', text: prevChar, pressed: false });
				return;
			}
			const sc = domCodeToScancode(e.code);
			if (sc !== null) {
				activeScancodes.delete(sc);
				sendInput({ kind: 'key', scancode: sc, pressed: false });
			}
			return;
		}

		// Printable characters without Ctrl/Alt/Meta shortcuts (or AltGr symbols on international layouts)
		// use RDP Fast-Path Unicode events so every keyboard layout (QWERTZ, AZERTY, Cyrillic, CJK, etc.)
		// types exact characters regardless of the remote session's keyboard layout.
		const isAltGr = e.getModifierState('AltGraph') || (e.ctrlKey && e.altKey && !e.metaKey);
		const isPlainPrintable = e.key.length === 1 && ((!e.ctrlKey && !e.altKey && !e.metaKey) || isAltGr);
		if (isPlainPrintable) {
			if (isAltGr) releaseModifiersForUnicode();
			activeUnicode.set(e.code, e.key);
			sendInput({ kind: 'unicode', text: e.key, pressed: true });
			return;
		}

		const sc = domCodeToScancode(e.code);
		if (sc !== null) {
			activeScancodes.add(sc);
			sendInput({ kind: 'key', scancode: sc, pressed: true });
		}
	}

	function onCompositionEnd(e: CompositionEvent) {
		if (connState !== 'connected' || !e.data) return;
		sendInput({ kind: 'unicode_tap', text: e.data });
	}

	function sendCtrlAltDel() {
		sendInput({ kind: 'ctrl_alt_del' });
	}

	function toggleFullscreen() {
		if (!stageEl) return;
		if (document.fullscreenElement) {
			void document.exitFullscreen().catch(() => {});
		} else {
			void stageEl.requestFullscreen().catch(() => {});
		}
	}

	onDestroy(() => {
		if (sessionKey) {
			void tauriInvoke('stop_embedded_rdp', { sessionKey }).catch(() => {});
		}
		detachListeners();
	});
</script>

<div class="flex flex-col gap-3 h-full min-h-[540px]">
	{#if !desktop}
		<div class="rounded-md border border-warning/40 bg-warning/10 px-3.5 py-2.5 text-xs text-foreground flex items-start gap-2.5">
			<Info class="h-4 w-4 text-warning shrink-0 mt-0.5" />
			<div>
				<span class="font-semibold">Desktop App Required:</span> In-app RDP runs an embedded IronRDP client over an audited tunnel. Open this device in the Noduno Desktop App to connect via RDP.
			</div>
		</div>
	{/if}

	<div class="rounded-md border border-border bg-surface p-3 space-y-3">
		<div class="flex flex-wrap items-center justify-between gap-2">
			<div class="flex items-center gap-2">
				<Monitor class="h-4 w-4 text-primary" />
				<h2 class="text-sm font-semibold">RDP Session</h2>
				{#if connState === 'connected'}
					<span class="text-xs font-medium text-success">Connected ({desktopWidth}x{desktopHeight})</span>
				{:else if connState === 'connecting'}
					<span class="text-xs text-muted-foreground">Connecting...</span>
				{/if}
			</div>
			<div class="flex flex-wrap items-center gap-2">
				{#if connState === 'connected' || connState === 'connecting'}
					<Button variant="secondary" size="sm" onclick={sendCtrlAltDel} disabled={connState !== 'connected'}>
						<Keyboard class="h-3.5 w-3.5" /> Ctrl+Alt+Del
					</Button>
					<Button variant="secondary" size="sm" onclick={toggleFullscreen} disabled={connState !== 'connected'}>
						<Maximize2 class="h-3.5 w-3.5" /> Fullscreen
					</Button>
					<Button variant="destructive" size="sm" onclick={disconnectInApp}>
						<Square class="h-3.5 w-3.5" /> Disconnect
					</Button>
				{:else}
					<Button variant="default" size="sm" onclick={connectInApp} disabled={!desktop}>
						<Play class="h-3.5 w-3.5" /> Connect In-App
					</Button>
					<Button variant="secondary" size="sm" onclick={launchExternal} disabled={!desktop}>
						<ExternalLink class="h-3.5 w-3.5" /> Open External
					</Button>
				{/if}
			</div>
		</div>

		{#if connState === 'idle' || connState === 'error'}
			<div class="grid grid-cols-2 sm:grid-cols-6 gap-2.5 text-xs">
				<label class="block space-y-1 sm:col-span-2">
					<span class="text-muted-foreground">Target Host</span>
					<Input bind:value={remoteHost} placeholder="127.0.0.1 or LAN IP" />
				</label>
				<label class="block space-y-1">
					<span class="text-muted-foreground">Port</span>
					<Input type="number" bind:value={remotePort} min={1} max={65535} />
				</label>
				<label class="block space-y-1">
					<span class="text-muted-foreground">Username</span>
					<Input bind:value={username} placeholder="Administrator" />
				</label>
				<label class="block space-y-1">
					<span class="text-muted-foreground">Password</span>
					<Input type="password" bind:value={password} placeholder="Password" />
				</label>
				<label class="block space-y-1">
					<span class="text-muted-foreground">Resolution</span>
					<Select bind:value={resolution} class="w-full">
						<option value="1280x720">1280x720</option>
						<option value="1440x900">1440x900</option>
						<option value="1920x1080">1920x1080</option>
					</Select>
				</label>
			</div>
			<div class="grid grid-cols-1 sm:grid-cols-6 gap-2.5 text-xs">
				<label class="block space-y-1 sm:col-span-2">
					<span class="text-muted-foreground">Domain (optional)</span>
					<Input bind:value={domain} placeholder="CORP" />
				</label>
				<div class="sm:col-span-4 flex items-end justify-end gap-2">
					{#if externalTunnel}
						<Button variant="secondary" size="sm" onclick={copyExternalAddress}>
							<Copy class="h-3.5 w-3.5" /> 127.0.0.1:{externalTunnel.local_port}
						</Button>
						<Button variant="destructive" size="sm" onclick={closeExternal}>
							<Square class="h-3.5 w-3.5" /> Close External Tunnel
						</Button>
					{/if}
				</div>
			</div>
		{/if}

		{#if status}
			<div class="text-xs font-mono {connState === 'error' ? 'text-destructive' : 'text-muted-foreground'}">{status}</div>
		{/if}
	</div>

	<div
		bind:this={stageEl}
		class="relative flex-1 min-h-[420px] rounded-md border border-border bg-black overflow-hidden flex items-center justify-center"
	>
		{#if connState === 'connected' || connState === 'connecting'}
			<canvas
				bind:this={canvasEl}
				width={desktopWidth}
				height={desktopHeight}
				tabindex="0"
				onmousemove={onMouseMove}
				onmousedown={onMouseDown}
				onmouseup={onMouseUp}
				onwheel={onWheel}
				oncontextmenu={(e) => e.preventDefault()}
				onkeydown={(e) => onKey(e, true)}
				onkeyup={(e) => onKey(e, false)}
				oncompositionend={onCompositionEnd}
				onblur={releaseAllKeys}
				class="max-w-full max-h-full w-auto h-auto object-contain outline-none cursor-default"
			></canvas>
		{:else}
			<div class="text-center space-y-1.5 px-4">
				<Monitor class="h-8 w-8 text-muted-foreground/40 mx-auto" />
				<p class="text-xs text-muted-foreground">
					Enter credentials and click <span class="font-medium text-foreground">Connect In-App</span> to open an embedded Windows RDP session directly inside this tab.
				</p>
			</div>
		{/if}
	</div>
</div>
