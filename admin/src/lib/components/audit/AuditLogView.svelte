<script lang="ts">
	import { RefreshCw, Search, Download, X } from 'lucide-svelte';
	import { opsApi, type AuditQuery } from '$api/endpoints';
	import { inventory } from '$stores/inventory.svelte';
	import { saveWithDialog } from '$utils/save';
	import type { AuditEvent } from '$api/types';
	import Button from '$components/ui/Button.svelte';
	import Input from '$components/ui/Input.svelte';
	import Select from '$components/ui/Select.svelte';
	import Badge from '$components/ui/Badge.svelte';

	interface Props {
		deviceId?: number;
		title?: string;
	}

	let { deviceId, title = 'Audit Log' }: Props = $props();
	const embedded = $derived(deviceId !== undefined);

	let events = $state<AuditEvent[]>([]);
	let loading = $state(false);
	let saveMsg = $state('');
	let selected = $state<AuditEvent | null>(null);

	let q = $state('');
	let device = $state('');
	let username = $state('');
	let category = $state('');
	let severity = $state('');
	let errorsOnly = $state(false);
	let sort = $state('');
	let fromDate = $state('');
	let toDate = $state('');
	let limit = $state(200);

	function currentQuery(): AuditQuery {
		return {
			q,
			device: deviceId !== undefined ? String(deviceId) : device,
			username,
			category,
			severity,
			errors_only: errorsOnly,
			sort,
			from: fromDate,
			to: toDate,
			limit
		};
	}

	async function load() {
		loading = true;
		try {
			events = (await opsApi.audit(currentQuery())) ?? [];
		} finally {
			loading = false;
		}
	}

	function clearFilters() {
		q = '';
		device = '';
		username = '';
		category = '';
		severity = '';
		errorsOnly = false;
		sort = '';
		fromDate = '';
		toDate = '';
		limit = 200;
		void load();
	}

	async function exportCsv() {
		const blob = await opsApi.auditCsv(currentQuery());
		const saved = await saveWithDialog(blob, `noduno-audit-${deviceId ?? 'all'}-${new Date().toISOString().slice(0, 10)}.csv`);
		if (saved) saveMsg = saved;
	}

	$effect(() => {
		void inventory.version;
		void deviceId;
		void load();
	});
</script>

{#snippet actions()}
	{#if saveMsg}<span class="text-xs text-success truncate max-w-xs" title={saveMsg}>{saveMsg}</span>{/if}
	<Button size="sm" variant="secondary" onclick={exportCsv}><Download class="h-3.5 w-3.5" /> CSV</Button>
	<Button size="sm" variant="ghost" onclick={load}>
		<RefreshCw class={`h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`} /> Refresh
	</Button>
{/snippet}

<div class={`flex flex-col ${embedded ? 'h-[calc(100vh-7rem)] min-h-96 rounded-md border border-border overflow-hidden' : 'h-full'}`}>
	{#if !embedded}
		<div class="shrink-0 h-11 border-b border-border bg-surface px-4 flex items-center justify-between gap-3">
			<div class="flex items-center gap-2 min-w-0">
				<h1 class="text-sm font-semibold">{title}</h1>
				<span class="text-xs text-muted-foreground tabular-nums">{events.length} events</span>
			</div>
			<div class="flex items-center gap-1.5 shrink-0">{@render actions()}</div>
		</div>
	{/if}

	<form
		class="shrink-0 border-b border-border bg-surface/60 px-4 py-2 space-y-2"
		onsubmit={(e) => {
			e.preventDefault();
			void load();
		}}
	>
		<div class="flex flex-wrap items-center gap-2">
			<div class="flex-1 min-w-56">
				<Input bind:value={q} placeholder="Search (action, user, error, -exclude, trace_id:...)" />
			</div>
			<Input bind:value={username} placeholder="User" class="w-32" />
			{#if !embedded}
				<Input bind:value={device} placeholder="Device/IP" class="w-32" />
			{/if}
			<Select bind:value={category} onchange={() => void load()} class="w-32">
				<option value="">All categories</option>
				<option value="auth">auth</option>
				<option value="session">session</option>
				<option value="device">device</option>
				<option value="iam">iam</option>
				<option value="config">config</option>
				<option value="export">export</option>
				<option value="network">network</option>
				<option value="release">release</option>
			</Select>
			<Select bind:value={severity} onchange={() => void load()} class="w-28">
				<option value="">Severity</option>
				<option value="INFO">INFO</option>
				<option value="WARN">WARN</option>
				<option value="ERROR">ERROR</option>
				<option value="HIGH">HIGH</option>
			</Select>
			<Select bind:value={sort} onchange={() => void load()} class="w-32">
				<option value="">Newest first</option>
				<option value="id_asc">Oldest first</option>
				<option value="duration_desc">Slowest first</option>
				<option value="duration_asc">Fastest first</option>
			</Select>
			<Button type="submit" size="sm" variant="default"><Search class="h-3.5 w-3.5" /> Search</Button>
			<Button type="button" size="sm" variant="ghost" onclick={clearFilters}><X class="h-3.5 w-3.5" /> Clear</Button>
			{#if embedded}{@render actions()}{/if}
		</div>
		<div class="flex flex-wrap items-center gap-3 text-xs text-muted-foreground">
			<label class="inline-flex items-center gap-1.5">
				<span>From</span>
				<Input bind:value={fromDate} type="date" class="h-7 w-36 text-xs" />
			</label>
			<label class="inline-flex items-center gap-1.5">
				<span>To</span>
				<Input bind:value={toDate} type="date" class="h-7 w-36 text-xs" />
			</label>
			<label class="inline-flex items-center gap-1.5">
				<input type="checkbox" bind:checked={errorsOnly} onchange={() => void load()} />
				<span>Errors only</span>
			</label>
			<label class="inline-flex items-center gap-1.5">
				<span>Limit</span>
				<Select bind:value={limit} onchange={() => void load()} class="h-7 text-xs w-20">
					<option value={100}>100</option>
					<option value={200}>200</option>
					<option value={500}>500</option>
					<option value={1000}>1000</option>
				</Select>
			</label>
			{#if embedded}<span class="ml-auto tabular-nums">{events.length} events</span>{/if}
		</div>
	</form>

	<div class="flex-1 min-h-0 flex overflow-hidden">
		<div class="flex-1 min-w-0 overflow-y-auto">
			<table class="w-full text-xs border-collapse">
				<thead class="sticky top-0 z-10 bg-surface-alt text-muted-foreground border-b border-border">
					<tr>
						<th class="text-left px-3 py-2 font-medium">Time (UTC)</th>
						<th class="text-left px-3 py-2 font-medium">User</th>
						{#if !embedded}<th class="text-left px-3 py-2 font-medium">Device</th>{/if}
						<th class="text-left px-3 py-2 font-medium">Action</th>
						<th class="text-left px-3 py-2 font-medium">Category</th>
						<th class="text-left px-3 py-2 font-medium">Severity</th>
						<th class="text-left px-3 py-2 font-medium">Result</th>
						<th class="text-right px-3 py-2 font-medium">Duration</th>
					</tr>
				</thead>
				<tbody class="divide-y divide-border/50">
					{#each events as e (e.id)}
						<tr
							onclick={() => (selected = e)}
							class={`hover:bg-surface-alt/40 ${selected?.id === e.id ? 'bg-surface-alt/70' : ''}`}
						>
							<td class="px-3 py-1.5 whitespace-nowrap text-muted-foreground">{e.at}</td>
							<td class="px-3 py-1.5 font-medium">{e.username}</td>
							{#if !embedded}<td class="px-3 py-1.5 text-muted-foreground">{e.device || '-'}</td>{/if}
							<td class="px-3 py-1.5">{e.action}</td>
							<td class="px-3 py-1.5 text-muted-foreground">{e.category}</td>
							<td class="px-3 py-1.5"><Badge variant={e.severity === 'ERROR' || e.severity === 'HIGH' ? 'destructive' : e.severity === 'WARN' ? 'warning' : 'muted'}>{e.severity || 'INFO'}</Badge></td>
							<td class="px-3 py-1.5"><Badge variant={e.result === 'ok' ? 'success' : 'destructive'}>{e.result}</Badge></td>
							<td class="px-3 py-1.5 text-right text-muted-foreground tabular-nums">{e.duration_ms ? `${e.duration_ms} ms` : '-'}</td>
						</tr>
					{:else}
						<tr><td colspan={embedded ? 7 : 8} class="px-3 py-8 text-center text-muted-foreground">No matching audit events.</td></tr>
					{/each}
				</tbody>
			</table>
		</div>

		{#if selected}
			<aside class="w-80 shrink-0 border-l border-border bg-surface p-3 overflow-y-auto space-y-2.5 text-xs select-text">
				<div class="flex items-center justify-between border-b border-border pb-2">
					<span class="font-semibold">Event #{selected.id}</span>
					<button type="button" onclick={() => (selected = null)} class="text-muted-foreground hover:text-foreground">
						<X class="h-3.5 w-3.5" />
					</button>
				</div>
				<div><span class="text-muted-foreground">Time:</span> {selected.at}</div>
				<div><span class="text-muted-foreground">User:</span> {selected.username}</div>
				<div><span class="text-muted-foreground">Action:</span> {selected.action}</div>
				<div><span class="text-muted-foreground">Category:</span> {selected.category}</div>
				<div><span class="text-muted-foreground">Result:</span> <Badge variant={selected.result === 'ok' ? 'success' : 'destructive'}>{selected.result}</Badge></div>
				{#if selected.error}
					<div class="text-destructive break-words"><span class="text-muted-foreground">Error:</span> {selected.error}</div>
				{/if}
				{#if selected.session}
					<div class="break-all"><span class="text-muted-foreground">Session:</span> <code>{selected.session}</code></div>
				{/if}
				{#if selected.trace_id}
					<div class="break-all"><span class="text-muted-foreground">Trace ID:</span> <code>{selected.trace_id}</code></div>
				{/if}
				{#if selected.record_hash}
					<div class="break-all"><span class="text-muted-foreground">Hash:</span> <code>{selected.record_hash}</code></div>
				{/if}
				{#if selected.metadata && selected.metadata !== '{}'}
					<div>
						<div class="text-muted-foreground mb-1">Metadata:</div>
						<pre class="bg-background border border-border rounded p-2 text-[11px] overflow-x-auto whitespace-pre-wrap break-all">{selected.metadata}</pre>
					</div>
				{/if}
			</aside>
		{/if}
	</div>
</div>
