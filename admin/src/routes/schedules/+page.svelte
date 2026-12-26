<script lang="ts">
	import { RefreshCw, Plus, Play, Pause, Trash2, Zap } from 'lucide-svelte';
	import { api } from '$api/client';
	import { opsApi } from '$api/endpoints';
	import { inventory } from '$stores/inventory.svelte';
	import { confirmDialog } from '$stores/dialog.svelte';
	import type { ScheduledJob } from '$api/types';
	import Button from '$components/ui/Button.svelte';
	import Input from '$components/ui/Input.svelte';
	import Select from '$components/ui/Select.svelte';
	import Badge from '$components/ui/Badge.svelte';
	import Modal from '$components/ui/Modal.svelte';

	interface RunRecord {
		id: number;
		job_id: number;
		started_at: string;
		status: string;
		summary: string;
	}

	let jobs = $state<ScheduledJob[]>([]);
	let runs = $state<RunRecord[]>([]);
	let createOpen = $state(false);
	let name = $state('');
	let actionId = $state('agent.restart');
	let targetGroup = $state('');
	let scheduleType = $state('interval');
	let scheduleExpr = $state('1h');
	let error = $state('');

	async function load() {
		const [j, r] = await Promise.all([opsApi.schedules(), api.get<RunRecord[]>('/schedules/runs')]);
		jobs = j ?? [];
		runs = r ?? [];
	}

	async function saveJob() {
		error = '';
		try {
			await api.post('/schedules', {
				name: name.trim(),
				action_id: actionId,
				target_group: targetGroup,
				schedule_type: scheduleType,
				schedule_expr: scheduleExpr.trim(),
				timezone: 'UTC'
			});
			createOpen = false;
			name = '';
			await load();
		} catch (err) {
			error = err instanceof Error ? err.message : String(err);
		}
	}

	async function jobOp(id: number, op: 'pause' | 'resume' | 'run-now' | 'delete') {
		if (op === 'delete') {
			if (!(await confirmDialog('Delete this scheduled job?'))) return;
			await api.del(`/schedules/${id}`);
		} else {
			await api.post(`/schedules/${id}/${op}`);
		}
		await load();
	}

	$effect(() => {
		void inventory.version;
		void load();
	});
</script>

<div class="flex flex-col h-full">
	<div class="page-toolbar shrink-0 md:h-11 border-b border-border bg-surface px-4 flex items-center justify-between gap-2">
		<h1 class="text-sm font-semibold">Schedules</h1>
		<div class="flex items-center gap-2">
			<Button size="sm" variant="ghost" onclick={load}><RefreshCw class="h-3.5 w-3.5" /></Button>
			<Button size="sm" variant="default" onclick={() => { targetGroup = inventory.groups[0]?.Name ?? ''; createOpen = true; }}>
				<Plus class="h-3.5 w-3.5" /> New Schedule
			</Button>
		</div>
	</div>
	<div class="flex-1 overflow-y-auto p-4 space-y-4">
		<div class="rounded-md border border-border bg-surface overflow-hidden">
			<table class="w-full text-xs">
				<thead class="bg-surface-alt text-muted-foreground border-b border-border">
					<tr>
						<th class="text-left px-3 py-2 font-medium">Name</th>
						<th class="text-left px-3 py-2 font-medium">Action</th>
						<th class="text-left px-3 py-2 font-medium">Target</th>
						<th class="text-left px-3 py-2 font-medium">Schedule</th>
						<th class="text-left px-3 py-2 font-medium">Status</th>
						<th class="text-left px-3 py-2 font-medium">Runs</th>
						<th class="text-right px-3 py-2 font-medium">Controls</th>
					</tr>
				</thead>
				<tbody class="divide-y divide-border/50">
					{#each jobs as j (j.id)}
						<tr class="hover:bg-surface-alt/40">
							<td class="px-3 py-2 font-medium">{j.name}</td>
							<td class="px-3 py-2 text-muted-foreground">{j.action_id}</td>
							<td class="px-3 py-2 text-muted-foreground">{j.target_group || 'All'}</td>
							<td class="px-3 py-2 font-mono text-[11px]">{j.schedule_type}: {j.schedule_expr}</td>
							<td class="px-3 py-2"><Badge variant={j.status === 'active' ? 'success' : 'muted'}>{j.status}</Badge></td>
							<td class="px-3 py-2 text-muted-foreground">{j.run_count}</td>
							<td class="px-3 py-2">
								<div class="flex items-center justify-end gap-1">
									<Button size="sm" variant="ghost" title="Run now" onclick={() => jobOp(j.id, 'run-now')}><Zap class="h-3.5 w-3.5" /></Button>
									{#if j.status === 'active'}
										<Button size="sm" variant="ghost" title="Pause" onclick={() => jobOp(j.id, 'pause')}><Pause class="h-3.5 w-3.5" /></Button>
									{:else}
										<Button size="sm" variant="ghost" title="Resume" onclick={() => jobOp(j.id, 'resume')}><Play class="h-3.5 w-3.5" /></Button>
									{/if}
									<Button size="sm" variant="ghost" class="text-destructive" onclick={() => jobOp(j.id, 'delete')}><Trash2 class="h-3.5 w-3.5" /></Button>
								</div>
							</td>
						</tr>
					{:else}
						<tr><td colspan="7" class="px-3 py-8 text-center text-muted-foreground">No scheduled jobs configured.</td></tr>
					{/each}
				</tbody>
			</table>
		</div>

		<div class="rounded-md border border-border bg-surface overflow-hidden">
			<div class="px-3 py-2 border-b border-border text-xs font-semibold">Recent Runs ({runs.length})</div>
			<table class="w-full text-xs">
				<thead class="bg-surface-alt text-muted-foreground">
					<tr><th class="text-left px-3 py-1.5">Started</th><th class="text-left px-3 py-1.5">Job #</th><th class="text-left px-3 py-1.5">Status</th><th class="text-left px-3 py-1.5">Summary</th></tr>
				</thead>
				<tbody class="divide-y divide-border/50">
					{#each runs as r (r.id)}
						<tr>
							<td class="px-3 py-1.5 text-muted-foreground">{r.started_at}</td>
							<td class="px-3 py-1.5">#{r.job_id}</td>
							<td class="px-3 py-1.5"><Badge variant={r.status === 'ok' ? 'success' : 'warning'}>{r.status}</Badge></td>
							<td class="px-3 py-1.5 text-muted-foreground">{r.summary}</td>
						</tr>
					{:else}
						<tr><td colspan="4" class="px-3 py-6 text-center text-muted-foreground">No schedule runs recorded yet.</td></tr>
					{/each}
				</tbody>
			</table>
		</div>
	</div>
</div>

<Modal bind:open={createOpen} title="New Scheduled Job" widthClass="max-w-lg" onclose={() => (createOpen = false)}>
	<div class="space-y-3">
		<label class="block space-y-1">
			<span class="text-xs text-muted-foreground">Job Name</span>
			<Input bind:value={name} placeholder="Nightly Restart" />
		</label>
		<div class="grid grid-cols-2 gap-3">
			<label class="block space-y-1">
				<span class="text-xs text-muted-foreground">Action</span>
				<Select bind:value={actionId} class="w-full">
					<option value="agent.restart">Restart Agent</option>
					<option value="power.reboot">Reboot</option>
					<option value="power.shutdown">Shutdown</option>
					<option value="lock.clear">Clear Restrictions</option>
					<option value="notify.popup">Send Popup</option>
				</Select>
			</label>
			<label class="block space-y-1">
				<span class="text-xs text-muted-foreground">Target Group</span>
				<Select bind:value={targetGroup} class="w-full">
					<option value="">All Groups</option>
					{#each inventory.groups as g}
						<option value={g.Name}>{g.Name}</option>
					{/each}
				</Select>
			</label>
		</div>
		<div class="grid grid-cols-2 gap-3">
			<label class="block space-y-1">
				<span class="text-xs text-muted-foreground">Schedule Type</span>
				<Select bind:value={scheduleType} class="w-full">
					<option value="interval">Interval (e.g. 1h, 30m)</option>
					<option value="cron">Cron (e.g. 0 3 * * *)</option>
				</Select>
			</label>
			<label class="block space-y-1">
				<span class="text-xs text-muted-foreground">Expression</span>
				<Input bind:value={scheduleExpr} placeholder="1h" />
			</label>
		</div>
		{#if error}<div class="text-xs text-destructive">{error}</div>{/if}
	</div>
	{#snippet footer()}
		<Button variant="ghost" onclick={() => (createOpen = false)}>Cancel</Button>
		<Button variant="default" onclick={saveJob} disabled={!name.trim()}>Create Schedule</Button>
	{/snippet}
</Modal>
