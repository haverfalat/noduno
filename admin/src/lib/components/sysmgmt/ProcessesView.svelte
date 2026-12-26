<script lang="ts">
	import { RefreshCw, OctagonX } from 'lucide-svelte';
	import { sysMgmtCall } from '$api/session';
	import { confirmDialog } from '$stores/dialog.svelte';
	import Button from '$components/ui/Button.svelte';
	import Input from '$components/ui/Input.svelte';
	import { formatBytes } from '$utils/format';

	interface Proc {
		pid: number;
		name: string;
		user: string;
		cpu: number;
		mem_bytes: number;
		command: string;
	}

	interface Props {
		deviceId: number;
	}

	let { deviceId }: Props = $props();
	let procs = $state<Proc[]>([]);
	let query = $state('');
	let loading = $state(false);
	let status = $state('');

	async function load() {
		loading = true;
		status = '';
		try {
			const resp = await sysMgmtCall<{ processes?: Proc[] }>(deviceId, { op: 'proc.list' });
			procs = resp.processes ?? [];
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		} finally {
			loading = false;
		}
	}

	async function killProc(p: Proc) {
		if (!(await confirmDialog(`Kill ${p.name} (PID ${p.pid})?`))) return;
		try {
			await sysMgmtCall(deviceId, { op: 'proc.kill', pid: p.pid });
			await load();
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		}
	}

	const filtered = $derived(
		procs.filter((p) => {
			if (!query.trim()) return true;
			const q = query.trim().toLowerCase();
			return `${p.name} ${p.pid} ${p.user} ${p.command}`.toLowerCase().includes(q);
		})
	);

	$effect(() => {
		if (deviceId) load();
	});
</script>

<div class="space-y-3">
	<div class="flex items-center gap-2">
		<Input bind:value={query} placeholder="Filter processes by name, PID, or user..." class="max-w-sm" />
		<Button size="sm" variant="ghost" onclick={load} disabled={loading}>
			<RefreshCw class={`h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`} /> Refresh
		</Button>
		<span class="text-xs text-muted-foreground">{filtered.length} processes {status ? `, ${status}` : ''}</span>
	</div>

	<div class="rounded-md border border-border bg-surface overflow-hidden">
		<table class="w-full text-xs">
			<thead class="bg-surface-alt text-muted-foreground border-b border-border">
				<tr>
					<th class="text-left px-3 py-2 font-medium">PID</th>
					<th class="text-left px-3 py-2 font-medium">Name</th>
					<th class="text-left px-3 py-2 font-medium">User</th>
					<th class="text-right px-3 py-2 font-medium">CPU</th>
					<th class="text-right px-3 py-2 font-medium">Memory</th>
					<th class="text-right px-3 py-2 font-medium">Action</th>
				</tr>
			</thead>
			<tbody class="divide-y divide-border/50">
				{#each filtered as p (p.pid)}
					<tr class="hover:bg-surface-alt/40">
						<td class="px-3 py-1.5 font-mono text-muted-foreground">{p.pid}</td>
						<td class="px-3 py-1.5 font-medium" title={p.command}>{p.name}</td>
						<td class="px-3 py-1.5 text-muted-foreground">{p.user || '-'}</td>
						<td class="px-3 py-1.5 text-right">{(p.cpu ?? 0).toFixed(1)}%</td>
						<td class="px-3 py-1.5 text-right text-muted-foreground">{formatBytes(p.mem_bytes)}</td>
						<td class="px-3 py-1.5 text-right">
							<Button size="sm" variant="ghost" class="text-destructive" onclick={() => killProc(p)}>
								<OctagonX class="h-3.5 w-3.5" /> Kill
							</Button>
						</td>
					</tr>
				{:else}
					<tr><td colspan="6" class="px-3 py-8 text-center text-muted-foreground">{loading ? 'Loading processes...' : 'No processes'}</td></tr>
				{/each}
			</tbody>
		</table>
	</div>
</div>
