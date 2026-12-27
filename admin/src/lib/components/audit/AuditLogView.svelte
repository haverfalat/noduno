<script lang="ts">
	import { RefreshCw, Search, Download, X, Copy, Check, ExternalLink, Filter } from 'lucide-svelte';
	import { opsApi, type AuditQuery } from '$api/endpoints';
	import { inventory } from '$stores/inventory.svelte';
	import { saveWithDialog } from '$utils/save';
	import { openDeviceWindow } from '$utils/windows';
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
	let copied = $state(false);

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
	let actionPrefix = $state('');

	const eventChips = [
		{ id: '', label: 'All Events' },
		{ id: 'network.', label: 'Network' },
		{ id: 'hardware.', label: 'Hardware' },
		{ id: 'system.', label: 'System' },
		{ id: 'session.', label: 'Sessions' },
		{ id: 'app.,browser.', label: 'Apps & Tabs' },
		{ id: 'process.', label: 'Processes' },
		{ id: 'network.port.', label: 'Ports' },
		{ id: 'software.', label: 'Software' },
		{ id: 'security.', label: 'Security' },
		{ id: 'clipboard.', label: 'Clipboard' }
	];

	function selectChip(id: string) {
		actionPrefix = id;
		if (id) category = 'device_activity';
		else if (category === 'device_activity') category = '';
		void load();
	}

	const deviceMap = $derived(new Map(inventory.devices.map((d) => [d.ID, d])));

	function deviceLabel(e: AuditEvent): string {
		if (!e.device) return '-';
		const host = e.device_host || deviceMap.get(e.device)?.Host || '';
		return host ? `${host} (#${e.device})` : `#${e.device}`;
	}

	function deviceMeta(e: AuditEvent): { host: string; group: string; ip: string } {
		const cached = e.device ? deviceMap.get(e.device) : undefined;
		return {
			host: e.device_host || cached?.Host || '',
			group: e.device_group || cached?.Group || '',
			ip: e.device_ip || cached?.IP || ''
		};
	}

	function parseMeta(raw?: string): Record<string, unknown> | null {
		if (!raw || raw === '{}' || raw === 'null') return null;
		try {
			const parsed = JSON.parse(raw);
			if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
				return parsed as Record<string, unknown>;
			}
			return { value: parsed };
		} catch {
			return null;
		}
	}

	function formatMetaValue(v: unknown): string {
		if (v === null || v === undefined) return '';
		if (typeof v === 'string') return v;
		if (typeof v === 'number' || typeof v === 'boolean') return String(v);
		try {
			return JSON.stringify(v);
		} catch {
			return String(v);
		}
	}

	function summarizeEvent(e: AuditEvent): string {
		const parts: string[] = [];
		if (e.error) parts.push(`error: ${e.error}`);
		const meta = parseMeta(e.metadata);
		if (meta) {
			for (const [k, v] of Object.entries(meta)) {
				const s = formatMetaValue(v);
				if (!s) continue;
				parts.push(`${k}=${s}`);
				if (parts.length >= 4) break;
			}
		}
		if (parts.length === 0 && e.session) {
			parts.push(`session=${e.session.slice(0, 12)}`);
		}
		return parts.join(', ');
	}

	function prettyMeta(raw?: string): string {
		if (!raw || raw === '{}') return '';
		try {
			return JSON.stringify(JSON.parse(raw), null, 2);
		} catch {
			return raw;
		}
	}

	function currentQuery(): AuditQuery {
		return {
			q,
			device: deviceId !== undefined ? String(deviceId) : device,
			username,
			action: actionPrefix || undefined,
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
		actionPrefix = '';
		limit = 200;
		void load();
	}

	function filterBy(patch: { q?: string; username?: string; device?: string; category?: string }) {
		if (patch.q !== undefined) q = patch.q;
		if (patch.username !== undefined) username = patch.username;
		if (patch.device !== undefined && !embedded) device = patch.device;
		if (patch.category !== undefined) category = patch.category;
		void load();
	}

	async function copySelectedJson() {
		if (!selected) return;
		const payload = {
			...selected,
			metadata: parseMeta(selected.metadata) ?? selected.metadata
		};
		await navigator.clipboard.writeText(JSON.stringify(payload, null, 2)).catch(() => {});
		copied = true;
		setTimeout(() => {
			copied = false;
		}, 1500);
	}

	async function exportCsv() {
		const blob = await opsApi.auditCsv(currentQuery());
		const saved = await saveWithDialog(blob, `noduno-audit-${deviceId ?? 'all'}-${new Date().toISOString().slice(0, 10)}.csv`);
		if (saved) saveMsg = saved;
	}

	const selectedMeta = $derived(selected ? parseMeta(selected.metadata) : null);
	const selectedDevice = $derived(selected ? deviceMeta(selected) : null);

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
				<Input bind:value={q} placeholder="Search (action, user, error, -exclude, trace_id:..., meta:...)" />
			</div>
			<Input bind:value={username} placeholder="User" class="w-32" />
			{#if !embedded}
				<Input bind:value={device} placeholder="Device/IP/Group" class="w-36" />
			{/if}
			<Select bind:value={category} onchange={() => void load()} class="w-32">
				<option value="">All categories</option>
				<option value="auth">auth</option>
				<option value="session">session</option>
				<option value="device">device</option>
				<option value="device_activity">device_activity</option>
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
				<Input bind:value={fromDate} type="datetime-local" class="h-7 w-44 text-xs" />
			</label>
			<label class="inline-flex items-center gap-1.5">
				<span>To</span>
				<Input bind:value={toDate} type="datetime-local" class="h-7 w-44 text-xs" />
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
		<div class="flex flex-wrap items-center gap-1">
			{#each eventChips as chip}
				<button
					type="button"
					onclick={() => selectChip(chip.id)}
					class={`px-2 py-0.5 rounded text-[11px] border transition-colors ${actionPrefix === chip.id ? 'bg-primary text-primary-foreground border-primary' : 'bg-background text-muted-foreground border-border hover:text-foreground'}`}
				>
					{chip.label}
				</button>
			{/each}
		</div>
	</form>

	<div class="flex-1 min-h-0 flex overflow-hidden">
		<div class="flex-1 min-w-0 overflow-auto">
			<table class="w-full text-xs border-collapse">
				<thead class="sticky top-0 z-10 bg-surface-alt text-muted-foreground border-b border-border">
					<tr>
						<th class="text-left px-3 py-2 font-medium whitespace-nowrap">Time (UTC)</th>
						<th class="text-left px-3 py-2 font-medium whitespace-nowrap">User</th>
						{#if !embedded}<th class="text-left px-3 py-2 font-medium whitespace-nowrap">Device</th>{/if}
						<th class="text-left px-3 py-2 font-medium whitespace-nowrap">Action</th>
						<th class="text-left px-3 py-2 font-medium whitespace-nowrap">Details</th>
						<th class="text-left px-3 py-2 font-medium whitespace-nowrap">Category</th>
						<th class="text-left px-3 py-2 font-medium whitespace-nowrap">Severity</th>
						<th class="text-left px-3 py-2 font-medium whitespace-nowrap">Result</th>
						<th class="text-right px-3 py-2 font-medium whitespace-nowrap">Duration</th>
					</tr>
				</thead>
				<tbody class="divide-y divide-border/50">
					{#each events as e (e.id)}
						<tr
							onclick={() => (selected = e)}
							class={`cursor-pointer hover:bg-surface-alt/40 ${selected?.id === e.id ? 'bg-surface-alt/80' : ''}`}
						>
							<td class="px-3 py-1.5 whitespace-nowrap text-muted-foreground tabular-nums">{e.at}</td>
							<td class="px-3 py-1.5 font-medium whitespace-nowrap">{e.username}</td>
							{#if !embedded}
								<td class="px-3 py-1.5 whitespace-nowrap text-muted-foreground" title={e.device_ip || ''}>
									{deviceLabel(e)}
								</td>
							{/if}
							<td class="px-3 py-1.5 font-mono text-[11px] whitespace-nowrap">{e.action}</td>
							<td class="px-3 py-1.5 text-muted-foreground max-w-xs truncate" title={summarizeEvent(e)}>
								{#if e.error}
									<span class="text-destructive">{e.error}</span>
								{:else}
									{summarizeEvent(e) || '-'}
								{/if}
							</td>
							<td class="px-3 py-1.5 text-muted-foreground whitespace-nowrap">{e.category || '-'}</td>
							<td class="px-3 py-1.5 whitespace-nowrap">
								<Badge variant={e.severity === 'ERROR' || e.severity === 'HIGH' ? 'destructive' : e.severity === 'WARN' ? 'warning' : 'muted'}>
									{e.severity || 'INFO'}
								</Badge>
							</td>
							<td class="px-3 py-1.5 whitespace-nowrap">
								<Badge variant={e.result === 'ok' ? 'success' : 'destructive'}>{e.result}</Badge>
							</td>
							<td class="px-3 py-1.5 text-right text-muted-foreground tabular-nums whitespace-nowrap">
								{e.duration_ms ? `${e.duration_ms} ms` : '-'}
							</td>
						</tr>
					{:else}
						<tr><td colspan={embedded ? 8 : 9} class="px-3 py-8 text-center text-muted-foreground">No matching audit events.</td></tr>
					{/each}
				</tbody>
			</table>
		</div>

		{#if selected}
			<aside class="fixed inset-0 z-40 md:static md:z-auto w-full md:w-96 shrink-0 md:border-l border-border bg-surface p-3.5 overflow-y-auto space-y-3 text-xs select-text">
				<div class="flex items-center justify-between gap-2 border-b border-border pb-2.5">
					<div class="min-w-0">
						<div class="font-semibold text-foreground">Event #{selected.id}</div>
						<div class="text-[11px] text-muted-foreground tabular-nums">{selected.at} UTC</div>
					</div>
					<div class="flex items-center gap-1 shrink-0">
						<Button size="sm" variant="ghost" onclick={copySelectedJson} title="Copy event JSON">
							{#if copied}<Check class="h-3.5 w-3.5 text-success" />{:else}<Copy class="h-3.5 w-3.5" />{/if}
						</Button>
						<button type="button" onclick={() => (selected = null)} class="p-1 text-muted-foreground hover:text-foreground" aria-label="Close details">
							<X class="h-3.5 w-3.5" />
						</button>
					</div>
				</div>

				<div class="flex flex-wrap items-center gap-1.5">
					<Badge variant={selected.result === 'ok' ? 'success' : 'destructive'}>{selected.result}</Badge>
					<Badge variant={selected.severity === 'ERROR' || selected.severity === 'HIGH' ? 'destructive' : selected.severity === 'WARN' ? 'warning' : 'muted'}>
						{selected.severity || 'INFO'}
					</Badge>
					{#if selected.category}<Badge variant="muted">{selected.category}</Badge>{/if}
					{#if selected.duration_ms}<Badge variant="muted">{selected.duration_ms} ms</Badge>{/if}
				</div>

				<div class="rounded border border-border/80 bg-background/50 p-2.5 space-y-1.5">
					<div class="text-[11px] text-muted-foreground uppercase tracking-wide">Action</div>
					<div class="font-mono text-xs break-all text-foreground">{selected.action}</div>
				</div>

				{#if selected.error}
					<div class="rounded border border-destructive/40 bg-destructive/10 p-2.5 space-y-1">
						<div class="text-[11px] text-destructive font-semibold uppercase tracking-wide">Error</div>
						<div class="text-destructive break-words font-mono text-[11px]">{selected.error}</div>
					</div>
				{/if}

				<dl class="grid grid-cols-[90px_1fr] gap-x-2 gap-y-1.5 text-xs">
					<dt class="text-muted-foreground">Actor</dt>
					<dd class="flex items-center justify-between gap-1 min-w-0">
						<span class="font-medium truncate">{selected.username}</span>
						<button
							type="button"
							class="text-muted-foreground hover:text-primary shrink-0"
							title="Filter by this user"
							onclick={() => filterBy({ username: selected!.username })}
						>
							<Filter class="h-3 w-3" />
						</button>
					</dd>

					<dt class="text-muted-foreground">Device</dt>
					<dd class="space-y-0.5 min-w-0">
						{#if selected.device}
							<div class="flex items-center justify-between gap-1">
								<span class="font-medium truncate">{deviceLabel(selected)}</span>
								<div class="flex items-center gap-1 shrink-0">
									{#if !embedded}
										<button
											type="button"
											class="text-muted-foreground hover:text-primary"
											title="Filter by this device"
											onclick={() => filterBy({ device: String(selected!.device) })}
										>
											<Filter class="h-3 w-3" />
										</button>
										<button
											type="button"
											class="text-muted-foreground hover:text-primary"
											title="Open device"
											onclick={() => openDeviceWindow(selected!.device, selectedDevice?.host || `Device ${selected!.device}`, undefined, true)}
										>
											<ExternalLink class="h-3 w-3" />
										</button>
									{/if}
								</div>
							</div>
							{#if selectedDevice?.group || selectedDevice?.ip}
								<div class="text-[11px] text-muted-foreground truncate">
									{[selectedDevice.group, selectedDevice.ip].filter(Boolean).join(' / ')}
								</div>
							{/if}
						{:else}
							<span class="text-muted-foreground">Global / Server</span>
						{/if}
					</dd>

					{#if selected.session}
						<dt class="text-muted-foreground">Session</dt>
						<dd class="flex items-center justify-between gap-1 min-w-0">
							<code class="text-[11px] break-all">{selected.session}</code>
							<button
								type="button"
								class="text-muted-foreground hover:text-primary shrink-0"
								title="Filter by session"
								onclick={() => filterBy({ q: `session:${selected!.session}` })}
							>
								<Filter class="h-3 w-3" />
							</button>
						</dd>
					{/if}

					{#if selected.trace_id}
						<dt class="text-muted-foreground">Trace ID</dt>
						<dd class="flex items-center justify-between gap-1 min-w-0">
							<code class="text-[11px] break-all">{selected.trace_id}</code>
							<button
								type="button"
								class="text-muted-foreground hover:text-primary shrink-0"
								title="Filter by trace ID"
								onclick={() => filterBy({ q: `trace_id:${selected!.trace_id}` })}
							>
								<Filter class="h-3 w-3" />
							</button>
						</dd>
					{/if}

					{#if selected.request_id}
						<dt class="text-muted-foreground">Request ID</dt>
						<dd><code class="text-[11px] break-all">{selected.request_id}</code></dd>
					{/if}

					{#if selected.record_hash}
						<dt class="text-muted-foreground">Record Hash</dt>
						<dd><code class="text-[11px] break-all text-muted-foreground">{selected.record_hash}</code></dd>
					{/if}

					{#if selected.prev_hash}
						<dt class="text-muted-foreground">Prev Hash</dt>
						<dd><code class="text-[11px] break-all text-muted-foreground">{selected.prev_hash}</code></dd>
					{/if}
				</dl>

				{#if selectedMeta && Object.keys(selectedMeta).length > 0}
					<div class="space-y-1.5 pt-1 border-t border-border">
						<div class="text-[11px] text-muted-foreground uppercase tracking-wide">Metadata</div>
						<dl class="grid grid-cols-[100px_1fr] gap-x-2 gap-y-1 text-[11px]">
							{#each Object.entries(selectedMeta) as [k, v]}
								<dt class="text-muted-foreground font-mono truncate" title={k}>{k}</dt>
								<dd class="font-mono break-all text-foreground">{formatMetaValue(v)}</dd>
							{/each}
						</dl>
						<pre class="bg-background border border-border rounded p-2 text-[11px] overflow-x-auto whitespace-pre-wrap break-all">{prettyMeta(selected.metadata)}</pre>
					</div>
				{:else if selected.metadata && selected.metadata !== '{}'}
					<div class="space-y-1 pt-1 border-t border-border">
						<div class="text-[11px] text-muted-foreground uppercase tracking-wide">Metadata</div>
						<pre class="bg-background border border-border rounded p-2 text-[11px] overflow-x-auto whitespace-pre-wrap break-all">{selected.metadata}</pre>
					</div>
				{/if}
			</aside>
		{/if}
	</div>
</div>
