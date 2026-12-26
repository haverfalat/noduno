<script lang="ts">
	import { RefreshCw, Play, Square, RotateCw } from 'lucide-svelte';
	import { sysMgmtCall } from '$api/session';
	import Button from '$components/ui/Button.svelte';
	import Input from '$components/ui/Input.svelte';
	import Badge from '$components/ui/Badge.svelte';

	interface Svc {
		name: string;
		display_name: string;
		status: string;
		startup: string;
	}

	interface Props {
		deviceId: number;
	}

	let { deviceId }: Props = $props();
	let services = $state<Svc[]>([]);
	let query = $state('');
	let loading = $state(false);
	let status = $state('');

	async function load() {
		loading = true;
		status = '';
		try {
			const resp = await sysMgmtCall<{ services?: Svc[] }>(deviceId, { op: 'svc.list' });
			services = resp.services ?? [];
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		} finally {
			loading = false;
		}
	}

	async function svcAction(name: string, op: string) {
		try {
			await sysMgmtCall(deviceId, { op, service: name });
			await load();
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		}
	}

	const filtered = $derived(
		services.filter((s) => {
			if (!query.trim()) return true;
			const q = query.trim().toLowerCase();
			return `${s.name} ${s.display_name} ${s.status}`.toLowerCase().includes(q);
		})
	);

	$effect(() => {
		if (deviceId) load();
	});
</script>

<div class="space-y-3">
	<div class="flex items-center gap-2">
		<Input bind:value={query} placeholder="Filter services..." class="max-w-sm" />
		<Button size="sm" variant="ghost" onclick={load} disabled={loading}>
			<RefreshCw class={`h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`} /> Refresh
		</Button>
		<span class="text-xs text-muted-foreground">{filtered.length} services {status ? `, ${status}` : ''}</span>
	</div>

	<div class="rounded-md border border-border bg-surface overflow-hidden">
		<table class="w-full text-xs">
			<thead class="bg-surface-alt text-muted-foreground border-b border-border">
				<tr>
					<th class="text-left px-3 py-2 font-medium">Service</th>
					<th class="text-left px-3 py-2 font-medium">Display Name</th>
					<th class="text-left px-3 py-2 font-medium">Status</th>
					<th class="text-left px-3 py-2 font-medium">Startup</th>
					<th class="text-right px-3 py-2 font-medium">Control</th>
				</tr>
			</thead>
			<tbody class="divide-y divide-border/50">
				{#each filtered as s (s.name)}
					<tr class="hover:bg-surface-alt/40">
						<td class="px-3 py-1.5 font-mono">{s.name}</td>
						<td class="px-3 py-1.5">{s.display_name || '-'}</td>
						<td class="px-3 py-1.5">
							<Badge variant={s.status.toLowerCase().includes('run') || s.status.toLowerCase().includes('active') ? 'success' : 'muted'}>
								{s.status}
							</Badge>
						</td>
						<td class="px-3 py-1.5 text-muted-foreground">{s.startup || '-'}</td>
						<td class="px-3 py-1.5">
							<div class="flex items-center justify-end gap-1">
								<Button size="sm" variant="ghost" onclick={() => svcAction(s.name, 'svc.start')}><Play class="h-3.5 w-3.5" /></Button>
								<Button size="sm" variant="ghost" onclick={() => svcAction(s.name, 'svc.stop')}><Square class="h-3.5 w-3.5" /></Button>
								<Button size="sm" variant="ghost" onclick={() => svcAction(s.name, 'svc.restart')}><RotateCw class="h-3.5 w-3.5" /></Button>
							</div>
						</td>
					</tr>
				{:else}
					<tr><td colspan="5" class="px-3 py-8 text-center text-muted-foreground">{loading ? 'Loading services...' : 'No services'}</td></tr>
				{/each}
			</tbody>
		</table>
	</div>
</div>
