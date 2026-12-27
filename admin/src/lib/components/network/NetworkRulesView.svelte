<script lang="ts">
	import { Plus, Trash2, RefreshCw, Info, Play, Square, Copy } from 'lucide-svelte';
	import { api } from '$api/client';
	import { auth } from '$stores/auth.svelte';
	import { isTauriDesktop } from '$utils/windows';
	import { formatBytes } from '$utils/format';
	import Button from '$components/ui/Button.svelte';
	import Input from '$components/ui/Input.svelte';

	const desktop = isTauriDesktop();

	interface PortRule {
		id: number;
		name: string;
		local_port: number;
		remote_host: string;
		remote_port: number;
		active: boolean;
	}

	interface VPNRule {
		id: number;
		name: string;
		cidr: string;
		active: boolean;
	}

	interface TunnelInfo {
		key: string;
		kind: string;
		device_id: number;
		local_port: number;
		target: string;
		active_conns: number;
		bytes_in: number;
		bytes_out: number;
		last_error?: string;
	}

	interface Props {
		deviceId: number;
	}

	let { deviceId }: Props = $props();
	let portRules = $state<PortRule[]>([]);
	let vpnRules = $state<VPNRule[]>([]);
	let activeTunnels = $state<Record<string, TunnelInfo>>({});
	let status = $state('');

	let pfName = $state('');
	let pfLocal = $state(0);
	let pfHost = $state('127.0.0.1');
	let pfRemote = $state(8080);

	let vpnName = $state('');
	let vpnCIDR = $state('10.0.0.0/24');
	let vpnSocksPort = $state(0);

	function invoke<T>(cmd: string, args?: Record<string, unknown>): Promise<T> {
		const inv = (window as unknown as { __TAURI_INTERNALS__?: { invoke?: (c: string, a?: unknown) => Promise<T> } })
			.__TAURI_INTERNALS__?.invoke;
		if (!inv) return Promise.reject(new Error('Desktop tunnel runner unavailable in browser'));
		return inv(cmd, args);
	}

	async function refreshTunnels() {
		if (!desktop) return;
		try {
			const list = await invoke<TunnelInfo[]>('list_tunnels');
			const map: Record<string, TunnelInfo> = {};
			for (const t of list ?? []) map[t.key] = t;
			activeTunnels = map;
		} catch {
			// ignore
		}
	}

	async function load() {
		const [p, v] = await Promise.all([
			api.get<PortRule[]>(`/devices/${deviceId}/port-forwards`),
			api.get<VPNRule[]>(`/devices/${deviceId}/vpn-routes`)
		]);
		portRules = p ?? [];
		vpnRules = v ?? [];
		await refreshTunnels();
	}

	async function addPort() {
		await api.post(`/devices/${deviceId}/port-forwards`, {
			name: pfName,
			local_port: Number(pfLocal),
			remote_host: pfHost,
			remote_port: Number(pfRemote)
		});
		pfName = '';
		await load();
	}

	async function addVPN() {
		await api.post(`/devices/${deviceId}/vpn-routes`, { name: vpnName, cidr: vpnCIDR });
		vpnName = '';
		await load();
	}

	async function startPort(r: PortRule) {
		status = '';
		try {
			const info = await invoke<TunnelInfo>('start_port_forward', {
				server: auth.server,
				token: auth.token,
				deviceId,
				ruleId: r.id,
				localPort: r.local_port || 0,
				remoteHost: r.remote_host || '127.0.0.1',
				remotePort: r.remote_port
			});
			status = `Listening on 127.0.0.1:${info.local_port} -> ${info.target}`;
			await refreshTunnels();
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		}
	}

	async function startVPN(r: VPNRule) {
		status = '';
		try {
			const info = await invoke<TunnelInfo>('start_cidr_proxy', {
				server: auth.server,
				token: auth.token,
				deviceId,
				ruleId: r.id,
				cidr: r.cidr,
				localPort: Number(vpnSocksPort) || 0
			});
			status = `Subnet ${info.target} active (auto-routed via system PAC + HTTP/SOCKS5 on 127.0.0.1:${info.local_port})`;
			await refreshTunnels();
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		}
	}

	async function stopKey(key: string) {
		await invoke('stop_tunnel', { key }).catch(() => {});
		await refreshTunnels();
	}

	async function copyText(txt: string) {
		await navigator.clipboard.writeText(txt).catch(() => {});
		status = `Copied ${txt}`;
	}

	$effect(() => {
		if (!deviceId) return;
		void load();
		if (!desktop) return;
		const timer = setInterval(() => void refreshTunnels(), 2000);
		return () => clearInterval(timer);
	});
</script>

<div class="space-y-4">
	{#if !desktop}
		<div class="rounded-md border border-warning/40 bg-warning/10 px-3.5 py-2.5 text-xs text-foreground flex items-start gap-2.5">
			<Info class="h-4 w-4 text-warning shrink-0 mt-0.5" />
			<div>
				<span class="font-semibold">Web Browser Limitation:</span> Local TCP listeners and SOCKS5 subnet proxies cannot bind OS sockets inside a browser. You can manage saved rules here, and use the Desktop App to start active tunnels.
			</div>
		</div>
	{/if}

	<div class="flex items-center justify-between gap-2">
		{#if status}
			<span class="text-xs text-muted-foreground font-mono truncate">{status}</span>
		{:else}
			<span></span>
		{/if}
		<Button size="sm" variant="ghost" onclick={load}><RefreshCw class="h-3.5 w-3.5" /> Refresh</Button>
	</div>

	<div class="rounded-md border border-border bg-surface p-4 space-y-3">
		<h2 class="text-sm font-semibold">Port Forwarding Rules</h2>
		<div class="flex flex-wrap items-center gap-2">
			<Input bind:value={pfName} placeholder="Rule name" class="w-36" />
			<Input type="number" bind:value={pfLocal} placeholder="Local port (0=auto)" class="w-36" />
			<Input bind:value={pfHost} placeholder="Remote host" class="w-36" />
			<Input type="number" bind:value={pfRemote} placeholder="Remote port" class="w-28" />
			<Button size="sm" variant="default" onclick={addPort}><Plus class="h-3.5 w-3.5" /> Add</Button>
		</div>
		<table class="w-full text-xs">
			<thead class="bg-surface-alt text-muted-foreground">
				<tr>
					<th class="text-left px-2.5 py-1.5">Name</th>
					<th class="text-left px-2.5 py-1.5">Mapping</th>
					<th class="text-left px-2.5 py-1.5">Tunnel</th>
					<th class="text-right px-2.5 py-1.5">Actions</th>
				</tr>
			</thead>
			<tbody class="divide-y divide-border/50">
				{#each portRules as r (r.id)}
					{@const key = `pf:${deviceId}:${r.id}`}
					{@const t = activeTunnels[key]}
					<tr>
						<td class="px-2.5 py-1.5 font-medium">{r.name || `#${r.id}`}</td>
						<td class="px-2.5 py-1.5 font-mono">:{r.local_port || 'auto'} -> {r.remote_host}:{r.remote_port}</td>
						<td class="px-2.5 py-1.5">
							{#if t}
								<span class="text-success font-medium">127.0.0.1:{t.local_port}</span>
								<span class="text-muted-foreground ml-2 tabular-nums">({t.active_conns} conn, {formatBytes(t.bytes_in + t.bytes_out)})</span>
								{#if t.last_error}
									<div class="text-[11px] text-destructive mt-0.5">{t.last_error}</div>
								{/if}
							{:else}
								<span class="text-muted-foreground">Stopped</span>
							{/if}
						</td>
						<td class="px-2.5 py-1.5 text-right space-x-1">
							{#if desktop}
								{#if t}
									<Button size="sm" variant="ghost" onclick={() => copyText(`127.0.0.1:${t.local_port}`)} title="Copy local address"><Copy class="h-3.5 w-3.5" /></Button>
									<Button size="sm" variant="secondary" onclick={() => stopKey(key)}><Square class="h-3 w-3" /> Stop</Button>
								{:else}
									<Button size="sm" variant="default" onclick={() => startPort(r)}><Play class="h-3 w-3" /> Start</Button>
								{/if}
							{/if}
							<Button size="sm" variant="ghost" class="text-destructive" onclick={async () => { if (t) await stopKey(key); await api.del(`/devices/${deviceId}/port-forwards/${r.id}`); await load(); }}>
								<Trash2 class="h-3.5 w-3.5" />
							</Button>
						</td>
					</tr>
				{:else}
					<tr><td colspan="4" class="px-2.5 py-4 text-center text-muted-foreground">No port forwarding rules</td></tr>
				{/each}
			</tbody>
		</table>
	</div>

	<div class="rounded-md border border-border bg-surface p-4 space-y-3">
		<div class="flex flex-wrap items-center justify-between gap-2">
			<h2 class="text-sm font-semibold">CIDR Subnet Access</h2>
			{#if desktop}
				<span class="text-[11px] text-muted-foreground">Auto-routes the CIDR subnet via system PAC (and serves HTTP/SOCKS5 on localhost).</span>
			{/if}
		</div>
		<div class="flex flex-wrap items-center gap-2">
			<Input bind:value={vpnName} placeholder="Route name" class="w-40" />
			<Input bind:value={vpnCIDR} placeholder="10.0.0.0/24" class="w-40 font-mono" />
			{#if desktop}
				<Input type="number" bind:value={vpnSocksPort} placeholder="SOCKS5 port (0=auto)" class="w-40" />
			{/if}
			<Button size="sm" variant="default" onclick={addVPN}><Plus class="h-3.5 w-3.5" /> Add</Button>
		</div>
		<table class="w-full text-xs">
			<thead class="bg-surface-alt text-muted-foreground">
				<tr>
					<th class="text-left px-2.5 py-1.5">Name</th>
					<th class="text-left px-2.5 py-1.5">CIDR</th>
					<th class="text-left px-2.5 py-1.5">Proxy</th>
					<th class="text-right px-2.5 py-1.5">Actions</th>
				</tr>
			</thead>
			<tbody class="divide-y divide-border/50">
				{#each vpnRules as r (r.id)}
					{@const key = `vpn:${deviceId}:${r.id}`}
					{@const t = activeTunnels[key]}
					<tr>
						<td class="px-2.5 py-1.5 font-medium">{r.name || `#${r.id}`}</td>
						<td class="px-2.5 py-1.5 font-mono">{r.cidr}</td>
						<td class="px-2.5 py-1.5">
							{#if t}
								<span class="text-success font-medium font-mono">127.0.0.1:{t.local_port}</span>
								<span class="text-muted-foreground ml-2 tabular-nums">({t.active_conns} conn, {formatBytes(t.bytes_in + t.bytes_out)})</span>
								{#if t.last_error}
									<div class="text-[11px] text-destructive mt-0.5">{t.last_error}</div>
								{/if}
							{:else}
								<span class="text-muted-foreground">Stopped</span>
							{/if}
						</td>
						<td class="px-2.5 py-1.5 text-right space-x-1">
							{#if desktop}
								{#if t}
									<Button size="sm" variant="ghost" onclick={() => copyText(`socks5://127.0.0.1:${t.local_port}`)} title="Copy SOCKS5 URL"><Copy class="h-3.5 w-3.5" /></Button>
									<Button size="sm" variant="secondary" onclick={() => stopKey(key)}><Square class="h-3 w-3" /> Stop</Button>
								{:else}
									<Button size="sm" variant="default" onclick={() => startVPN(r)}><Play class="h-3 w-3" /> Start</Button>
								{/if}
							{/if}
							<Button size="sm" variant="ghost" class="text-destructive" onclick={async () => { if (t) await stopKey(key); await api.del(`/devices/${deviceId}/vpn-routes/${r.id}`); await load(); }}>
								<Trash2 class="h-3.5 w-3.5" />
							</Button>
						</td>
					</tr>
				{:else}
					<tr><td colspan="4" class="px-2.5 py-4 text-center text-muted-foreground">No VPN routes</td></tr>
				{/each}
			</tbody>
		</table>
	</div>
</div>
