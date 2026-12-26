<script lang="ts">
	import { Play, Square, Keyboard, Maximize2 } from 'lucide-svelte';
	import { openRawPortForwardSocket } from '$api/session';
	import { promptDialog } from '$stores/dialog.svelte';
	import Button from '$components/ui/Button.svelte';
	import Input from '$components/ui/Input.svelte';

	interface Props {
		deviceId: number;
	}

	let { deviceId }: Props = $props();

	let remoteHost = $state('127.0.0.1');
	let remotePort = $state(5900);
	let password = $state('');
	let viewOnly = $state(false);
	let scaleViewport = $state(true);
	let connected = $state(false);
	let connecting = $state(false);
	let status = $state('Ready to connect to a VNC server (local or LAN).');

	let containerEl = $state<HTMLDivElement | null>(null);
	let screenEl = $state<HTMLDivElement | null>(null);
	let rfb: import('@novnc/novnc').default | null = null;
	let rawWs: WebSocket | null = null;

	async function connect() {
		if (connecting || !screenEl) return;
		disconnect();
		connecting = true;
		status = `Opening audited VNC tunnel to ${remoteHost}:${remotePort}...`;
		try {
			const [{ default: RFB }, ws] = await Promise.all([
				import('@novnc/novnc'),
				openRawPortForwardSocket(deviceId, remoteHost.trim() || '127.0.0.1', Number(remotePort) || 5900)
			]);
			rawWs = ws;
			screenEl.innerHTML = '';
			const client = new RFB(screenEl, ws, {
				credentials: password ? { password } : undefined
			});
			client.viewOnly = viewOnly;
			client.scaleViewport = scaleViewport;
			client.background = '#000000';

			client.addEventListener('connect', () => {
				connected = true;
				connecting = false;
				status = `Connected to VNC (${remoteHost}:${remotePort})`;
			});
			client.addEventListener('disconnect', (ev: Event) => {
				const detail = (ev as CustomEvent<{ clean?: boolean }>).detail;
				connected = false;
				connecting = false;
				status = detail?.clean ? 'VNC disconnected.' : 'VNC connection lost.';
				rfb = null;
				rawWs = null;
			});
			client.addEventListener('credentialsrequired', async () => {
				const pw = await promptDialog('VNC server requires a password:', '', 'VNC Authentication');
				if (pw !== null) {
					password = pw;
					client.sendCredentials({ password: pw });
				} else {
					disconnect();
				}
			});
			client.addEventListener('securityfailure', (ev: Event) => {
				const detail = (ev as CustomEvent<{ reason?: string }>).detail;
				status = `VNC auth failed: ${detail?.reason || 'invalid credentials'}`;
			});
			rfb = client;
		} catch (err) {
			connecting = false;
			connected = false;
			status = err instanceof Error ? err.message : String(err);
		}
	}

	function disconnect() {
		try {
			rfb?.disconnect();
		} catch {
			// ignore
		}
		try {
			rawWs?.close();
		} catch {
			// ignore
		}
		rfb = null;
		rawWs = null;
		connected = false;
		connecting = false;
	}

	$effect(() => {
		if (rfb) {
			rfb.viewOnly = viewOnly;
			rfb.scaleViewport = scaleViewport;
		}
	});

	$effect(() => {
		return () => disconnect();
	});
</script>

<div bind:this={containerEl} class="rounded-md border border-border bg-surface flex flex-col overflow-hidden h-[78dvh]">
	<div class="shrink-0 border-b border-border px-2.5 py-2 flex flex-wrap items-center gap-1.5 text-xs">
		<Input bind:value={remoteHost} placeholder="127.0.0.1 or LAN IP" class="w-40" disabled={connected || connecting} />
		<Input type="number" bind:value={remotePort} min={1} max={65535} class="w-24" disabled={connected || connecting} />
		<Input type="password" bind:value={password} placeholder="VNC password (optional)" class="w-40" disabled={connected || connecting} />

		{#if !connected}
			<Button size="sm" variant="default" onclick={connect} disabled={connecting}>
				<Play class="h-3.5 w-3.5" /> {connecting ? 'Connecting...' : 'Connect'}
			</Button>
		{:else}
			<Button size="sm" variant="destructive" onclick={disconnect}>
				<Square class="h-3.5 w-3.5" /> Disconnect
			</Button>
		{/if}

		<label class="inline-flex items-center gap-1.5 px-2 h-7 text-xs text-foreground cursor-pointer select-none">
			<input type="checkbox" bind:checked={scaleViewport} class="accent-primary" /> Fit
		</label>
		<label class="inline-flex items-center gap-1.5 px-2 h-7 text-xs text-foreground cursor-pointer select-none">
			<input type="checkbox" bind:checked={viewOnly} class="accent-primary" /> View only
		</label>

		<Button size="sm" variant="secondary" onclick={() => rfb?.sendCtrlAltDel()} disabled={!connected}>
			<Keyboard class="h-3.5 w-3.5" /> Ctrl+Alt+Del
		</Button>
		<Button
			size="sm"
			variant="outline"
			class="ml-auto"
			onclick={() => {
				if (!containerEl) return;
				if (document.fullscreenElement) void document.exitFullscreen();
				else void containerEl.requestFullscreen?.().catch(() => {});
			}}
		>
			<Maximize2 class="h-3.5 w-3.5" /> Fullscreen
		</Button>
	</div>

	<div class="relative flex-1 min-h-0 bg-black overflow-hidden">
		<div bind:this={screenEl} class="w-full h-full"></div>
		{#if !connected}
			<div class="absolute inset-0 flex items-center justify-center pointer-events-none">
				<span class="text-xs text-muted-foreground bg-black/70 px-3 py-1.5 rounded">{status}</span>
			</div>
		{/if}
	</div>

	<div class="shrink-0 h-8 border-t border-border px-3 text-xs text-muted-foreground flex items-center justify-between gap-2">
		<span class="truncate">{status}</span>
		<span class="shrink-0">noVNC (RFB over Noduno tunnel)</span>
	</div>
</div>
