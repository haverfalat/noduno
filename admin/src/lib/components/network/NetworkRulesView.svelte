<script lang="ts">
	import { Plus, Trash2, RefreshCw, Info } from 'lucide-svelte';
	import { api } from '$api/client';
	import Button from '$components/ui/Button.svelte';
	import Input from '$components/ui/Input.svelte';

	const isWebBrowser = typeof window !== 'undefined' && !('__TAURI_INTERNALS__' in window);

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

	interface Props {
		deviceId: number;
	}

	let { deviceId }: Props = $props();
	let portRules = $state<PortRule[]>([]);
	let vpnRules = $state<VPNRule[]>([]);

	let pfName = $state('');
	let pfLocal = $state(0);
	let pfHost = $state('127.0.0.1');
	let pfRemote = $state(8080);

	let vpnName = $state('');
	let vpnCIDR = $state('10.0.0.0/24');

	async function load() {
		const [p, v] = await Promise.all([
			api.get<PortRule[]>(`/devices/${deviceId}/port-forwards`),
			api.get<VPNRule[]>(`/devices/${deviceId}/vpn-routes`)
		]);
		portRules = p ?? [];
		vpnRules = v ?? [];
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

	$effect(() => {
		if (deviceId) load();
	});
</script>

<div class="space-y-4">
	{#if isWebBrowser}
		<div class="rounded-md border border-warning/40 bg-warning/10 px-3.5 py-2.5 text-xs text-foreground flex items-start gap-2.5">
			<Info class="h-4 w-4 text-warning shrink-0 mt-0.5" />
			<div>
				<span class="font-semibold">Web Browser Limitation:</span> Local VPN tunnels and live TCP port-forward listeners cannot bind OS network sockets inside a web browser. You can manage saved rules here, and use the native Desktop App to start active tunnels or VPN routes.
			</div>
		</div>
	{/if}
	<div class="flex justify-end">
		<Button size="sm" variant="ghost" onclick={load}><RefreshCw class="h-3.5 w-3.5" /> Refresh</Button>
	</div>

	<div class="rounded-md border border-border bg-surface p-4 space-y-3">
		<h2 class="text-sm font-semibold">Port Forwarding Rules</h2>
		<div class="flex flex-wrap items-center gap-2">
			<Input bind:value={pfName} placeholder="Rule name" class="w-36" />
			<Input type="number" bind:value={pfLocal} placeholder="Local port" class="w-28" />
			<Input bind:value={pfHost} placeholder="Remote host" class="w-36" />
			<Input type="number" bind:value={pfRemote} placeholder="Remote port" class="w-28" />
			<Button size="sm" variant="default" onclick={addPort}><Plus class="h-3.5 w-3.5" /> Add</Button>
		</div>
		<table class="w-full text-xs">
			<thead class="bg-surface-alt text-muted-foreground">
				<tr><th class="text-left px-2.5 py-1.5">Name</th><th class="text-left px-2.5 py-1.5">Target</th><th class="text-right px-2.5 py-1.5">Delete</th></tr>
			</thead>
			<tbody class="divide-y divide-border/50">
				{#each portRules as r (r.id)}
					<tr>
						<td class="px-2.5 py-1.5 font-medium">{r.name || `#${r.id}`}</td>
						<td class="px-2.5 py-1.5 font-mono">:{r.local_port} -> {r.remote_host}:{r.remote_port}</td>
						<td class="px-2.5 py-1.5 text-right">
							<Button size="sm" variant="ghost" class="text-destructive" onclick={async () => { await api.del(`/devices/${deviceId}/port-forwards/${r.id}`); await load(); }}>
								<Trash2 class="h-3.5 w-3.5" />
							</Button>
						</td>
					</tr>
				{:else}
					<tr><td colspan="3" class="px-2.5 py-4 text-center text-muted-foreground">No port forwarding rules</td></tr>
				{/each}
			</tbody>
		</table>
	</div>

	<div class="rounded-md border border-border bg-surface p-4 space-y-3">
		<h2 class="text-sm font-semibold">VPN Routes</h2>
		<div class="flex flex-wrap items-center gap-2">
			<Input bind:value={vpnName} placeholder="Route name" class="w-40" />
			<Input bind:value={vpnCIDR} placeholder="10.0.0.0/24" class="w-44 font-mono" />
			<Button size="sm" variant="default" onclick={addVPN}><Plus class="h-3.5 w-3.5" /> Add</Button>
		</div>
		<table class="w-full text-xs">
			<thead class="bg-surface-alt text-muted-foreground">
				<tr><th class="text-left px-2.5 py-1.5">Name</th><th class="text-left px-2.5 py-1.5">CIDR</th><th class="text-right px-2.5 py-1.5">Delete</th></tr>
			</thead>
			<tbody class="divide-y divide-border/50">
				{#each vpnRules as r (r.id)}
					<tr>
						<td class="px-2.5 py-1.5 font-medium">{r.name || `#${r.id}`}</td>
						<td class="px-2.5 py-1.5 font-mono">{r.cidr}</td>
						<td class="px-2.5 py-1.5 text-right">
							<Button size="sm" variant="ghost" class="text-destructive" onclick={async () => { await api.del(`/devices/${deviceId}/vpn-routes/${r.id}`); await load(); }}>
								<Trash2 class="h-3.5 w-3.5" />
							</Button>
						</td>
					</tr>
				{:else}
					<tr><td colspan="3" class="px-2.5 py-4 text-center text-muted-foreground">No VPN routes</td></tr>
				{/each}
			</tbody>
		</table>
	</div>
</div>
