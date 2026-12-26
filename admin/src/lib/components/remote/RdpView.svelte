<script lang="ts">
	import { Monitor, Play, Square, Copy, Info } from 'lucide-svelte';
	import { auth } from '$stores/auth.svelte';
	import { isTauriDesktop } from '$utils/windows';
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
	let domain = $state('');
	let mode = $state('windowed');
	let resolution = $state('1440x900');
	let busy = $state(false);
	let status = $state('');
	let active = $state<{ tunnel_key: string; local_port: number; target: string; launcher: string } | null>(null);

	$effect(() => {
		if (!username && defaultUsername) username = defaultUsername;
	});

	function invoke<T>(cmd: string, args?: Record<string, unknown>): Promise<T> {
		const inv = (window as unknown as { __TAURI_INTERNALS__?: { invoke?: (c: string, a?: unknown) => Promise<T> } })
			.__TAURI_INTERNALS__?.invoke;
		if (!inv) return Promise.reject(new Error('Desktop app required for tunneled RDP'));
		return inv(cmd, args);
	}

	async function connectRdp() {
		busy = true;
		status = '';
		try {
			const [w, h] = resolution.split('x').map((n) => Number(n) || 0);
			const res = await invoke<{ tunnel_key: string; local_port: number; target: string; launcher: string }>('launch_rdp', {
				server: auth.server,
				token: auth.token,
				deviceId,
				remoteHost: remoteHost.trim() || '127.0.0.1',
				remotePort: Number(remotePort) || 3389,
				username: username.trim(),
				domain: domain.trim(),
				fullscreen: mode === 'fullscreen',
				width: w || 1440,
				height: h || 900
			});
			active = res;
			status = `RDP tunnel active on 127.0.0.1:${res.local_port} -> ${res.target} (${res.launcher})`;
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		} finally {
			busy = false;
		}
	}

	async function disconnectRdp() {
		if (!active) return;
		await invoke('stop_tunnel', { key: active.tunnel_key }).catch(() => {});
		active = null;
		status = 'RDP tunnel closed.';
	}

	async function copyAddress() {
		if (!active) return;
		const addr = `127.0.0.1:${active.local_port}`;
		await navigator.clipboard.writeText(addr).catch(() => {});
		status = `Copied ${addr}`;
	}
</script>

<div class="max-w-2xl space-y-4">
	{#if !desktop}
		<div class="rounded-md border border-warning/40 bg-warning/10 px-3.5 py-2.5 text-xs text-foreground flex items-start gap-2.5">
			<Info class="h-4 w-4 text-warning shrink-0 mt-0.5" />
			<div>
				<span class="font-semibold">Desktop App Required:</span> Tunneled RDP opens a local TCP listener and launches your OS RDP client (`mstsc`, Microsoft Remote Desktop, or `xfreerdp`). Open this device in the Noduno Desktop App to connect via RDP.
			</div>
		</div>
	{/if}

	<div class="rounded-md border border-border bg-surface p-4 space-y-4">
		<div class="flex items-center justify-between gap-2 border-b border-border pb-3">
			<div class="flex items-center gap-2">
				<Monitor class="h-4 w-4 text-primary" />
				<h2 class="text-sm font-semibold">RDP Login Session</h2>
			</div>
			{#if active}
				<span class="text-xs font-medium text-success">Tunnel Active (:{active.local_port})</span>
			{/if}
		</div>

		<p class="text-xs text-muted-foreground">
			Connects through an audited Noduno tunnel to port 3389 on this machine (`127.0.0.1`) or another host on its local network (e.g. `10.0.0.25`), then opens your native RDP login prompt.
		</p>

		<div class="grid grid-cols-1 sm:grid-cols-2 gap-3 text-xs">
			<label class="block space-y-1">
				<span class="text-muted-foreground">Target Host</span>
				<Input bind:value={remoteHost} placeholder="127.0.0.1 or LAN IP" />
			</label>
			<label class="block space-y-1">
				<span class="text-muted-foreground">RDP Port</span>
				<Input type="number" bind:value={remotePort} min={1} max={65535} />
			</label>
			<label class="block space-y-1">
				<span class="text-muted-foreground">Username (optional)</span>
				<Input bind:value={username} placeholder="Administrator" />
			</label>
			<label class="block space-y-1">
				<span class="text-muted-foreground">Domain (optional)</span>
				<Input bind:value={domain} placeholder="CORP" />
			</label>
			<label class="block space-y-1">
				<span class="text-muted-foreground">Window Mode</span>
				<Select bind:value={mode} class="w-full">
					<option value="windowed">Windowed</option>
					<option value="fullscreen">Fullscreen</option>
				</Select>
			</label>
			<label class="block space-y-1">
				<span class="text-muted-foreground">Resolution</span>
				<Select bind:value={resolution} disabled={mode === 'fullscreen'} class="w-full">
					<option value="1280x720">1280x720</option>
					<option value="1440x900">1440x900</option>
					<option value="1920x1080">1920x1080</option>
					<option value="2560x1440">2560x1440</option>
				</Select>
			</label>
		</div>

		<div class="flex flex-wrap items-center gap-2 pt-1">
			<Button variant="default" onclick={connectRdp} disabled={!desktop || busy}>
				<Play class="h-3.5 w-3.5" /> {busy ? 'Opening tunnel...' : 'Connect with RDP'}
			</Button>
			{#if active}
				<Button variant="secondary" onclick={copyAddress}>
					<Copy class="h-3.5 w-3.5" /> Copy 127.0.0.1:{active.local_port}
				</Button>
				<Button variant="destructive" onclick={disconnectRdp}>
					<Square class="h-3.5 w-3.5" /> Close Tunnel
				</Button>
			{/if}
		</div>

		{#if status}
			<div class="text-xs text-muted-foreground font-mono">{status}</div>
		{/if}
	</div>
</div>
