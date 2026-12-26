<script lang="ts">
	import { RotateCw, Trash2 } from 'lucide-svelte';
	import type { ProcessInfo } from '$api/types';
	import Button from '$components/ui/Button.svelte';
	import Input from '$components/ui/Input.svelte';
	import Modal from '$components/ui/Modal.svelte';
	import { confirmDialog } from '$stores/dialog.svelte';

	interface Props {
		open: boolean;
		host: string;
		procs: ProcessInfo[];
		onRefresh: () => void;
		onKill: (pids: number[]) => void;
		onclose: () => void;
	}

	let { open = $bindable(), host, procs, onRefresh, onKill, onclose }: Props = $props();
	let filter = $state('');
	let selectedPids = $state<number[]>([]);

	const filtered = $derived.by(() => {
		const q = filter.trim().toLowerCase();
		if (!q) return procs;
		return procs.filter(
			(p) =>
				String(p.PID).includes(q) ||
				(p.Name ?? '').toLowerCase().includes(q) ||
				(p.User ?? '').toLowerCase().includes(q) ||
				(p.Command ?? '').toLowerCase().includes(q)
		);
	});

	function toggle(pid: number) {
		selectedPids = selectedPids.includes(pid) ? selectedPids.filter((x) => x !== pid) : [...selectedPids, pid];
	}

	async function killSelected() {
		if (selectedPids.length === 0) return;
		if (!(await confirmDialog(`Terminate ${selectedPids.length} selected process(es)?`))) return;
		onKill(selectedPids);
		selectedPids = [];
	}
</script>

<Modal bind:open title={`Terminal Processes: ${host}`} widthClass="max-w-4xl" {onclose}>
	<div class="space-y-3">
		<div class="flex items-center gap-2">
			<Input bind:value={filter} placeholder="Filter processes..." class="flex-1" />
			<Button size="sm" variant="secondary" onclick={onRefresh}><RotateCw class="h-3.5 w-3.5" /> Refresh</Button>
			<Button size="sm" variant="destructive" onclick={killSelected} disabled={selectedPids.length === 0}>
				<Trash2 class="h-3.5 w-3.5" /> End process ({selectedPids.length})
			</Button>
		</div>
		<div class="max-h-96 overflow-y-auto rounded border border-border">
			<table class="w-full text-xs">
				<thead class="sticky top-0 bg-surface-alt border-b border-border text-muted-foreground">
					<tr>
						<th class="w-8 px-2 py-1.5"></th>
						<th class="text-left px-2 py-1.5">PID</th>
						<th class="text-left px-2 py-1.5">Name</th>
						<th class="text-left px-2 py-1.5">User</th>
						<th class="text-right px-2 py-1.5">CPU</th>
						<th class="text-right px-2 py-1.5">Mem</th>
						<th class="text-left px-2 py-1.5">Command</th>
					</tr>
				</thead>
				<tbody class="divide-y divide-border/60">
					{#each filtered as p (p.PID)}
						<tr onclick={() => toggle(p.PID)} class={`cursor-pointer ${selectedPids.includes(p.PID) ? 'bg-primary/15' : 'hover:bg-surface-alt/60'}`}>
							<td class="px-2 py-1 text-center"><input type="checkbox" checked={selectedPids.includes(p.PID)} class="accent-primary" /></td>
							<td class="px-2 py-1 font-mono">{p.PID}</td>
							<td class="px-2 py-1 font-medium">{p.Name}</td>
							<td class="px-2 py-1 text-muted-foreground">{p.User}</td>
							<td class="px-2 py-1 text-right">{(p.CPU ?? 0).toFixed(1)}%</td>
							<td class="px-2 py-1 text-right">{(p.Mem ?? 0).toFixed(1)}%</td>
							<td class="px-2 py-1 truncate max-w-xs font-mono text-[11px] text-muted-foreground" title={p.Command}>{p.Command}</td>
						</tr>
					{:else}
						<tr><td colspan="7" class="px-3 py-8 text-center text-muted-foreground">No processes loaded.</td></tr>
					{/each}
				</tbody>
			</table>
		</div>
	</div>
</Modal>
