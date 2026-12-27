<script lang="ts">
	import { Monitor, Radio, Power, Save } from 'lucide-svelte';
	import { sysMgmtCall } from '$api/session';
	import { devicesApi } from '$api/endpoints';
	import { inventory } from '$stores/inventory.svelte';
	import { confirmDialog } from '$stores/dialog.svelte';
	import type { Device } from '$api/types';
	import Button from '$components/ui/Button.svelte';
	import MetricBar from '$components/common/MetricBar.svelte';
	import LockModal from '$components/bulk/LockModal.svelte';
	import DemoCastModal from '$components/bulk/DemoCastModal.svelte';
	import WebsitesModal from '$components/bulk/WebsitesModal.svelte';
	import { formatBytes, formatOS, formatDuration } from '$utils/format';

	interface Props {
		device: Device;
		onTab: (tab: string) => void;
	}

	let { device, onTab }: Props = $props();
	let lockOpen = $state(false);
	let castOpen = $state(false);
	let websitesOpen = $state(false);
	let actionMsg = $state('');
	let notesDraft = $state('');
	let notesDeviceId = $state(0);
	let notesSaving = $state(false);
	let notesStatus = $state('');

	$effect(() => {
		if (device.ID !== notesDeviceId) {
			notesDeviceId = device.ID;
			notesDraft = device.notes ?? '';
			notesStatus = '';
		}
	});

	const notesDirty = $derived(notesDraft !== (device.notes ?? ''));

	async function saveNotes() {
		notesSaving = true;
		notesStatus = '';
		try {
			const res = await devicesApi.updateNotes(device.ID, notesDraft);
			notesDraft = res.notes ?? '';
			notesStatus = 'Saved';
			await inventory.refresh();
		} catch (err) {
			notesStatus = err instanceof Error ? err.message : String(err);
		} finally {
			notesSaving = false;
		}
	}

	async function powerAction(label: string, op: string, powerActionVal = '') {
		if (!(await confirmDialog(`Execute ${label} on ${device.Host}?`))) return;
		actionMsg = `Sending ${label}...`;
		try {
			await sysMgmtCall(device.ID, powerActionVal ? { op, power_action: powerActionVal } : { op });
			actionMsg = `Sent ${label} to ${device.Host}.`;
		} catch (err) {
			actionMsg = err instanceof Error ? err.message : String(err);
		}
	}
</script>

<div class="space-y-4 w-full">
	{#if actionMsg}
		<div class="rounded border border-border bg-surface px-3 py-2 text-xs text-foreground">{actionMsg}</div>
	{/if}

	{#if !device.Online}
		<div class="rounded border border-destructive/30 bg-destructive/10 px-3 py-2 text-xs text-foreground">
			Device is offline. Showing last known data{device.LastSeen ? ` from ${device.LastSeen} UTC` : ''}.
		</div>
	{/if}

	<section class="space-y-2">
		<div class="text-xs font-medium text-muted-foreground">Quick Actions</div>
		<div class="flex flex-wrap items-center gap-1.5">
			<Button size="sm" variant="default" disabled={!device.Online} onclick={() => onTab('surveillance')}>
				<Radio class="h-3.5 w-3.5" /> Surveillance
			</Button>
			<Button size="sm" variant="secondary" disabled={!device.Online} onclick={() => onTab('desktop')}>
				<Monitor class="h-3.5 w-3.5" /> Remote Desktop
			</Button>
			<Button size="sm" variant="secondary" disabled={!device.Online} onclick={() => onTab('terminal')}>Terminal</Button>
			<Button size="sm" variant="secondary" disabled={!device.Online} onclick={() => onTab('files')}>Files</Button>
			<Button size="sm" variant="secondary" disabled={!device.Online} onclick={() => onTab('camera')}>Camera</Button>
			<Button size="sm" variant="secondary" onclick={() => onTab('audio')}>Audio</Button>
			<span class="h-4 w-px bg-border mx-1 hidden sm:inline-block"></span>
			<Button size="sm" variant="outline" disabled={!device.Online} onclick={() => (lockOpen = true)}>Restrictions</Button>
			<Button size="sm" variant="outline" disabled={!device.Online} onclick={() => (castOpen = true)}>Cast Screen</Button>
			<Button size="sm" variant="outline" disabled={!device.Online} onclick={() => (websitesOpen = true)}>Websites</Button>
			<Button size="sm" variant="outline" disabled={!device.Online} onclick={() => powerAction('Restart Agent', 'agent.restart')}>Restart Agent</Button>
			<Button size="sm" variant="outline" disabled={!device.Online} onclick={() => powerAction('Sleep', 'power.action', 'sleep')}>Sleep</Button>
			<Button size="sm" variant="outline" disabled={!device.Online} onclick={() => powerAction('Restart OS', 'power.action', 'restart')}>Restart OS</Button>
			<Button size="sm" variant="destructive" disabled={!device.Online} onclick={() => powerAction('Shut Down', 'power.action', 'shutdown')}>
				<Power class="h-3.5 w-3.5" /> Shut Down
			</Button>
		</div>
	</section>

	{#if device.Report?.Metrics}
		{@const m = device.Report.Metrics}
		<div class="rounded-md border border-border bg-surface grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-5 divide-y sm:divide-y-0 sm:divide-x divide-border tabular-nums">
			<div class="p-3.5 space-y-1.5">
				<MetricBar label="CPU" value={m.cpu_pct ?? 0} />
				<div class="text-[11px] text-muted-foreground">
					{m.temp_c > 0 ? `${m.temp_c.toFixed(1)} °C, ` : ''}{m.active_procs ?? 0} processes
				</div>
			</div>
			<div class="p-3.5 space-y-1.5">
				<MetricBar label="Memory" value={m.mem_pct ?? 0} />
				<div class="text-[11px] text-muted-foreground">{formatBytes(device.Memory)} installed</div>
			</div>
			<div class="p-3.5 space-y-1.5">
				<MetricBar label="Disk" value={m.disk_pct ?? 0} />
				<div class="text-[11px] text-muted-foreground">{device.Report.Volumes?.length ?? 0} volumes</div>
			</div>
			<div class="p-3.5 space-y-1.5">
				{#if m.battery_pct >= 0}<MetricBar label="Battery" value={m.battery_pct} />{:else}<strong>Power</strong>{/if}
				<div class="text-xs">AC power: {m.ac_online === undefined ? 'Unknown' : m.ac_online ? 'Yes' : 'No'}{#if m.battery_watts != null}, {m.battery_watts.toFixed(1)} W{/if}</div>
			</div>
			<div class="p-3.5 space-y-1.5"><strong>Network</strong><div class="text-[11px] text-muted-foreground">
					RX {formatBytes(m.net_rx_bps ?? 0)}/s, TX {formatBytes(m.net_tx_bps ?? 0)}/s
				</div>
			</div>
		</div>
	{/if}

	<div class="grid grid-cols-1 lg:grid-cols-2 gap-x-8 gap-y-6 text-xs tabular-nums">
		<div class="space-y-6">
			<section class="border-t border-border pt-3 space-y-1.5">
				<h3 class="text-xs font-semibold text-foreground mb-2">System</h3>
				<div class="flex justify-between gap-4 py-0.5"><span class="text-muted-foreground">Platform</span><span>{formatOS(device.OS)} {device.Arch}</span></div>
				<div class="flex justify-between gap-4 py-0.5"><span class="text-muted-foreground">Release</span><span class="text-right">{device.Report?.System || '-'}</span></div>
				<div class="flex justify-between gap-4 py-0.5"><span class="text-muted-foreground">Kernel</span><span class="text-right font-mono text-[11px]">{device.Report?.Kernel || '-'}</span></div>
				<div class="flex justify-between gap-4 py-0.5">
					<span class="text-muted-foreground">Virtual Machine</span>
					<span>{device.Report?.vm ? (device.Report.vm.detected ? `Yes (${device.Report.vm.vendor || 'detected'})` : 'No') : '-'}</span>
				</div>
				{#if device.Report?.vm?.signals?.length}
					<div class="flex justify-between gap-4 py-0.5">
						<span class="text-muted-foreground">VM Signals</span>
						<span class="text-right text-muted-foreground">{device.Report.vm.signals.join(', ')}</span>
					</div>
				{/if}
			</section>

			<section class="border-t border-border pt-3 space-y-1.5">
				<h3 class="text-xs font-semibold text-foreground mb-2">Hardware</h3>
				<div class="flex justify-between gap-4 py-0.5"><span class="text-muted-foreground">Model</span><span class="text-right">{device.Report?.Model || '-'}</span></div>
				<div class="flex justify-between gap-4 py-0.5"><span class="text-muted-foreground">Processor</span><span class="text-right">{device.Report?.Processor || '-'}</span></div>
				<div class="flex justify-between gap-4 py-0.5">
					<span class="text-muted-foreground">CPU Cores</span>
					<span>{device.Report?.Cores ? `${device.Report.Cores} physical / ${device.CPUs} logical` : `${device.CPUs} logical`}</span>
				</div>
				<div class="flex justify-between gap-4 py-0.5">
					<span class="text-muted-foreground">Graphics (GPU)</span>
					<span class="text-right">{device.Report?.Graphics?.length ? device.Report.Graphics.join(', ') : '-'}</span>
				</div>
				{#if device.Report?.Displays?.length}
					<div class="flex justify-between gap-4 py-0.5">
						<span class="text-muted-foreground">Displays</span>
						<span class="text-right">{device.Report.Displays.join(', ')}</span>
					</div>
				{/if}
				<div class="flex justify-between gap-4 py-0.5">
					<span class="text-muted-foreground">Memory</span>
					<span>{formatBytes(device.Memory)}{device.Report?.MemoryAvailable ? ` (${formatBytes(device.Report.MemoryAvailable)} free)` : ''}</span>
				</div>
				{#if device.Report?.SwapTotal}
					<div class="flex justify-between gap-4 py-0.5">
						<span class="text-muted-foreground">Swap / Pagefile</span>
						<span>{formatBytes(device.Report.SwapUsed ?? 0)} / {formatBytes(device.Report.SwapTotal)}</span>
					</div>
				{/if}
				{#if device.Report?.Metrics?.uptime_sec}
					<div class="flex justify-between gap-4 py-0.5">
						<span class="text-muted-foreground">Uptime</span>
						<span>{formatDuration(device.Report.Metrics.uptime_sec)}</span>
					</div>
				{/if}
			</section>
		</div>

		<div class="space-y-6">
			<section class="border-t border-border pt-3 space-y-1.5">
				<h3 class="text-xs font-semibold text-foreground mb-2">Inventory</h3>
				<div class="flex justify-between gap-4 py-0.5"><span class="text-muted-foreground">Host</span><span>{device.Host}</span></div>
				<div class="flex justify-between gap-4 py-0.5"><span class="text-muted-foreground">Account</span><span>{device.Username || '-'}</span></div>
				<div class="flex justify-between gap-4 py-0.5"><span class="text-muted-foreground">Group</span><span>{device.Group}</span></div>
				{#if device.profile_name}
					<div class="flex justify-between gap-4 py-0.5">
						<span class="text-muted-foreground">Profile</span>
						<span>{device.profile_name} v{device.profile_version}{#if !device.config_up_to_date} <span class="text-warning">(outdated)</span>{/if}</span>
					</div>
				{/if}
				<div class="flex justify-between gap-4 py-0.5"><span class="text-muted-foreground">Agent</span><span class="font-mono text-[11px]">{device.Version || '-'}</span></div>
				<div class="flex justify-between gap-4 py-0.5"><span class="text-muted-foreground">Enrollment IP</span><span class="font-mono text-[11px]">{device.IP || '-'}</span></div>
				<div class="flex justify-between gap-4 py-0.5"><span class="text-muted-foreground">Device ID</span><span class="font-mono text-[11px]">{device.ID}</span></div>
			</section>

			{#if device.Report?.UserSessions?.length}
				<section class="border-t border-border pt-3 space-y-1.5">
					<h3 class="text-xs font-semibold text-foreground mb-2">User Sessions</h3>
					{#each device.Report.UserSessions as us}
						<div class="flex justify-between gap-4 py-0.5">
							<span class="text-foreground truncate">{us.username || `Session ${us.session_id}`}</span>
							<span class={us.active ? 'text-success' : 'text-muted-foreground'}>{us.state || (us.active ? 'Active' : 'Disconnected')}</span>
						</div>
					{/each}
				</section>
			{/if}

			{#if device.Report?.LockState || device.Report?.demo_active}
				<section class="border-t border-border pt-3 space-y-1.5">
					<h3 class="text-xs font-semibold text-foreground mb-2">Restrictions &amp; Screen Cast</h3>
					<div class="flex justify-between gap-4 py-0.5"><span class="text-muted-foreground">Screen Cast</span><span>{device.Report.demo_active ? 'Active' : 'Inactive'}</span></div>
					<div class="flex justify-between gap-4 py-0.5"><span class="text-muted-foreground">Internet</span><span>{device.Report.LockState?.internet_disabled ? 'Disabled' : 'Enabled'}</span></div>
					<div class="flex justify-between gap-4 py-0.5"><span class="text-muted-foreground">Screen Lock</span><span>{device.Report.LockState?.screen_locked ? 'Locked' : 'Unlocked'}</span></div>
					<div class="flex justify-between gap-4 py-0.5"><span class="text-muted-foreground">Input Lock</span><span>{device.Report.LockState?.input_locked ? 'Locked' : 'Unlocked'}</span></div>
					<div class="flex justify-between gap-4 py-0.5"><span class="text-muted-foreground">Monitor</span><span>{device.Report.LockState?.monitor_off ? 'Blackout (Off)' : 'Normal'}</span></div>
				</section>
			{/if}

			<section class="border-t border-border pt-3 space-y-2">
				<div class="flex items-center justify-between gap-2">
					<h3 class="text-xs font-semibold text-foreground">Notes</h3>
					<div class="flex items-center gap-2">
						{#if notesStatus}
							<span class={`text-[11px] ${notesStatus === 'Saved' ? 'text-success' : 'text-destructive'}`}>{notesStatus}</span>
						{/if}
						<Button size="sm" variant="secondary" onclick={saveNotes} disabled={notesSaving || !notesDirty}>
							<Save class="h-3 w-3" /> {notesSaving ? 'Saving...' : 'Save'}
						</Button>
					</div>
				</div>
				<textarea
					bind:value={notesDraft}
					rows={4}
					placeholder="Add notes about this machine (location, asset tag, owner, maintenance history)..."
					class="w-full rounded-[4px] border border-border bg-background/80 p-2 text-xs text-foreground placeholder:text-muted-foreground/70 focus:outline-none focus:border-primary focus:ring-1 focus:ring-primary/40 resize-y"
				></textarea>
			</section>

			<section class="border-t border-border pt-3 space-y-1.5">
				<h3 class="text-xs font-semibold text-foreground mb-2">Network Interfaces</h3>
				{#each device.Report?.Interfaces ?? [] as iface}
					<div class="flex justify-between gap-4 py-0.5">
						<span class="text-muted-foreground truncate">{iface.Name}</span>
						<span class="font-mono text-[11px] truncate">{iface.Addresses?.join(', ') || '-'}</span>
					</div>
				{:else}
					<span class="text-muted-foreground">No interfaces reported.</span>
				{/each}
			</section>
		</div>
	</div>
</div>

<LockModal bind:open={lockOpen} targets={[device]} onclose={() => (lockOpen = false)} />
<DemoCastModal bind:open={castOpen} targets={[device]} onclose={() => (castOpen = false)} />
<WebsitesModal bind:open={websitesOpen} targets={[device]} onclose={() => (websitesOpen = false)} />
