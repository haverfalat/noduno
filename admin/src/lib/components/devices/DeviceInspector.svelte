<script lang="ts">
	import { Monitor, ExternalLink } from 'lucide-svelte';
	import { sysMgmtCall } from '$api/session';
	import { confirmDialog } from '$stores/dialog.svelte';
	import type { Device } from '$api/types';
	import Button from '$components/ui/Button.svelte';
	import MetricBar from '$components/common/MetricBar.svelte';
	import LockModal from '$components/bulk/LockModal.svelte';
	import DemoCastModal from '$components/bulk/DemoCastModal.svelte';
	import { formatOS } from '$utils/format';
	import { openDeviceWindow } from '$utils/windows';

	interface Props {
		device: Device | null;
	}

	let { device }: Props = $props();
	let lockOpen = $state(false);
	let castOpen = $state(false);

	async function restartAgent() {
		if (!device || !(await confirmDialog(`Restart the Noduno agent service on ${device.Host}?`))) return;
		try {
			await sysMgmtCall(device.ID, { op: 'agent.restart' });
		} catch {
			// agent exits on restart
		}
	}
</script>

<aside class="w-72 shrink-0 border-l border-border bg-background overflow-y-auto p-3.5 space-y-4">
	{#if !device}
		<div class="h-full flex flex-col items-center justify-center text-center px-4 text-muted-foreground space-y-1">
			<div class="text-xs font-medium text-foreground">No device selected</div>
			<p class="text-xs">Select a device to inspect telemetry and actions.</p>
		</div>
	{:else}
		<div class="space-y-1">
			<div class="flex items-center justify-between gap-2">
				<h2 class="text-sm font-semibold text-foreground truncate" title={device.Host}>{device.Host}</h2>
				<span class={`text-xs font-medium shrink-0 ${device.Online ? 'text-success' : 'text-destructive'}`}>
					{device.Online ? 'Online' : 'Offline'}
				</span>
			</div>
			<div class="text-xs text-muted-foreground truncate">
				{formatOS(device.OS)} {device.Arch}{device.Version ? ` (v${device.Version})` : ''}
			</div>
		</div>

		<div class="space-y-1.5">
			<Button
				variant="default"
				class="w-full"
				disabled={!device.Online}
				onclick={() => openDeviceWindow(device.ID, device.Host, 'desktop', false)}
			>
				<Monitor class="h-3.5 w-3.5" /> Remote Desktop
			</Button>
			<div class="grid grid-cols-2 gap-1.5">
				<Button size="sm" disabled={!device.Online} onclick={() => openDeviceWindow(device.ID, device.Host, 'surveillance', false)}>Surveillance</Button>
				<Button size="sm" disabled={!device.Online} onclick={() => openDeviceWindow(device.ID, device.Host, 'terminal', false)}>Terminal</Button>
				<Button size="sm" disabled={!device.Online} onclick={() => openDeviceWindow(device.ID, device.Host, 'files', false)}>Files</Button>
				<Button size="sm" disabled={!device.Online} onclick={() => openDeviceWindow(device.ID, device.Host, 'camera', false)}>Camera</Button>
				<Button size="sm" disabled={!device.Online} onclick={() => openDeviceWindow(device.ID, device.Host, 'audio', false)}>Audio</Button>
				<Button size="sm" disabled={!device.Online} onclick={() => (lockOpen = true)}>Restrictions</Button>
				<Button size="sm" disabled={!device.Online} onclick={() => (castOpen = true)}>Cast Screen</Button>
				<Button size="sm" disabled={!device.Online} onclick={() => openDeviceWindow(device.ID, device.Host, 'processes', false)}>Processes</Button>
				<Button size="sm" disabled={!device.Online} onclick={() => openDeviceWindow(device.ID, device.Host, 'services', false)}>Services</Button>
				<Button size="sm" disabled={!device.Online} onclick={() => openDeviceWindow(device.ID, device.Host, 'popups', false)}>Send Popup</Button>
				<Button size="sm" disabled={!device.Online} onclick={restartAgent}>Restart Agent</Button>
				<Button size="sm" onclick={() => openDeviceWindow(device.ID, device.Host, 'apps', false)}>Activity</Button>
			</div>
			<Button size="sm" variant="outline" class="w-full" onclick={() => openDeviceWindow(device.ID, device.Host, undefined, true)}>
				<ExternalLink class="h-3.5 w-3.5" /> Open Full Window
			</Button>
		</div>

		{#if device.Report?.Metrics}
			<div class="border-t border-border pt-3 space-y-2.5 tabular-nums">
				<div class="text-xs font-medium text-muted-foreground">Resources</div>
				<MetricBar label="CPU" value={device.Report.Metrics.cpu_pct ?? 0} />
				<MetricBar label="Memory" value={device.Report.Metrics.mem_pct ?? 0} />
				<MetricBar label="Disk" value={device.Report.Metrics.disk_pct ?? 0} />
			</div>
		{/if}

		<div class="border-t border-border pt-3 space-y-1.5 text-xs tabular-nums">
			<div class="font-medium text-muted-foreground mb-1">Details</div>
			<div class="flex justify-between gap-2"><span class="text-muted-foreground">Group</span><span class="truncate">{device.Group}</span></div>
			<div class="flex justify-between gap-2"><span class="text-muted-foreground">User</span><span class="truncate">{device.Username || '-'}</span></div>
			<div class="flex justify-between gap-2"><span class="text-muted-foreground">IP</span><span class="truncate font-mono text-[11px]">{device.IP || '-'}</span></div>
			<div class="flex justify-between gap-2">
				<span class="text-muted-foreground">VM</span>
				<span>
					{#if device.Report?.vm}
						{device.Report.vm.detected ? `Yes${device.Report.vm.vendor ? ` (${device.Report.vm.vendor})` : ''}` : 'No'}
					{:else}
						-
					{/if}
				</span>
			</div>
			<div class="flex justify-between gap-2">
				<span class="text-muted-foreground">Profile</span>
				<span class="truncate">
					{#if device.profile_name}
						{device.profile_name} v{device.profile_version}
					{:else}
						Default
					{/if}
				</span>
			</div>
			<div class="flex justify-between gap-2"><span class="text-muted-foreground">Last seen</span><span class="truncate font-mono text-[11px]">{device.LastSeen}</span></div>
		</div>

		{#if device.notes}
			<div class="border-t border-border pt-3 space-y-1 text-xs">
				<div class="font-medium text-muted-foreground">Notes</div>
				<p class="text-foreground/90 whitespace-pre-wrap break-words">{device.notes}</p>
			</div>
		{/if}
	{/if}
</aside>

{#if device}
	<LockModal bind:open={lockOpen} targets={[device]} onclose={() => (lockOpen = false)} />
	<DemoCastModal bind:open={castOpen} targets={[device]} onclose={() => (castOpen = false)} />
{/if}
