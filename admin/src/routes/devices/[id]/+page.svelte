<script lang="ts">
	import { page } from '$app/stores';
	import { base } from '$app/paths';
	import { ArrowLeft } from 'lucide-svelte';
	import { inventory } from '$stores/inventory.svelte';
	import { confirmDialog } from '$stores/dialog.svelte';
	import { sysMgmtCall } from '$api/session';
	import Button from '$components/ui/Button.svelte';
	import Badge from '$components/ui/Badge.svelte';
	import MetricBar from '$components/common/MetricBar.svelte';
	import DeviceSidebar from '$components/devices/DeviceSidebar.svelte';
	import DeviceOverview from '$components/devices/DeviceOverview.svelte';
	import RemoteDesktopView from '$components/remote/RemoteDesktopView.svelte';
	import RdpView from '$components/remote/RdpView.svelte';
	import VncView from '$components/remote/VncView.svelte';
	import CameraView from '$components/remote/CameraView.svelte';
	import SurveillanceView from '$components/remote/SurveillanceView.svelte';
	import TerminalView from '$components/remote/TerminalView.svelte';
	import FileBrowserView from '$components/remote/FileBrowserView.svelte';
	import AudioPanel from '$components/remote/AudioPanel.svelte';
	import MediaPlayerView from '$components/remote/MediaPlayerView.svelte';
	import PopupView from '$components/remote/PopupView.svelte';
	import ClipboardView from '$components/remote/ClipboardView.svelte';
	import ProcessesView from '$components/sysmgmt/ProcessesView.svelte';
	import ServicesView from '$components/sysmgmt/ServicesView.svelte';
	import RegistryView from '$components/sysmgmt/RegistryView.svelte';
	import HardwareView from '$components/sysmgmt/HardwareView.svelte';
	import DiagnosticsView from '$components/sysmgmt/DiagnosticsView.svelte';
	import NetworkRulesView from '$components/network/NetworkRulesView.svelte';
	import AppsActivityView from '$components/activity/AppsActivityView.svelte';
	import DiskActivityView from '$components/activity/DiskActivityView.svelte';
	import ScreenshotsViewer from '$components/activity/ScreenshotsViewer.svelte';
	import DeviceMetricsAuditView from '$components/activity/DeviceMetricsAuditView.svelte';
	import DeviceConfigPanel from '$components/profiles/DeviceConfigPanel.svelte';
	import { formatBytes, formatOS } from '$utils/format';
	import { isTauriDesktop } from '$utils/windows';

	const deviceId = $derived(Number($page.params.id));
	const device = $derived(inventory.devices.find((d) => d.ID === deviceId) ?? null);
	const isStandaloneWindow = $derived(typeof window !== 'undefined' && (window.opener !== null || isTauriDesktop()));
	let activeTab = $state('overview');
	let filesInitialPath = $state('');

	$effect(() => {
		const q = $page.url.searchParams.get('tab');
		activeTab = q === 'tools' ? 'overview' : q || 'overview';
	});

</script>

<div class="flex flex-col h-full w-full overflow-hidden">
	<header class="shrink-0 h-11 border-b border-border bg-surface px-2.5 md:px-3.5 flex items-center justify-between gap-2">
		<div class="flex items-center gap-2 min-w-0">
			{#if device}
				<img src={`${base}/icon.png`} alt="" class="h-5 w-5 shrink-0 block" />
			{/if}
			{#if !isStandaloneWindow}
				<a href={`${base}/devices`} aria-label="Back to devices" title="Back to devices" class="inline-flex items-center gap-1 text-xs leading-none text-muted-foreground hover:text-foreground shrink-0"><ArrowLeft size={16} /><span class="hidden md:inline">Devices</span></a>
			{/if}
			{#if device}
				<h1 class="text-sm font-semibold leading-none truncate">{device.Host}</h1>
				<span class={`text-xs font-medium leading-none whitespace-nowrap shrink-0 ${device.Online ? 'text-success' : 'text-destructive'}`}>{device.Online ? 'Online' : 'Offline'}</span>
				{#if device.Report?.headless}
					<span class="text-xs font-medium leading-none text-warning whitespace-nowrap shrink-0">Headless</span>
				{/if}
				<span class="text-xs leading-none text-muted-foreground hidden md:inline-flex items-center whitespace-nowrap truncate">
					{formatOS(device.OS)} {device.Arch}, {device.Group}
				</span>
			{/if}
		</div>

	</header>

	<div class="flex-1 min-h-0 flex flex-col md:flex-row overflow-hidden">
		<DeviceSidebar {activeTab} headless={!!device?.Report?.headless} onSelect={(id) => (activeTab = id)} />

		<div class="flex-1 min-w-0 overflow-auto p-2 md:p-4">
			{#if !device}
				<div class="py-12 text-center text-sm text-muted-foreground">Device not found.</div>
			{:else if activeTab === 'overview'}
				<DeviceOverview {device} onTab={(t) => (activeTab = t)} />
			{:else if activeTab === 'desktop'}
				<RemoteDesktopView {deviceId} deviceHost={device.Host} />
			{:else if activeTab === 'rdp'}
				<RdpView {deviceId} defaultUsername={device.Username} />
			{:else if activeTab === 'vnc'}
				<VncView {deviceId} />
			{:else if activeTab === 'surveillance'}
				<SurveillanceView {device} />
			{:else if activeTab === 'camera'}
				<CameraView {deviceId} deviceHost={device.Host} />
			{:else if activeTab === 'audio'}
				<AudioPanel {device} />
			{:else if activeTab === 'media'}
				<MediaPlayerView {deviceId} />
			{:else if activeTab === 'terminal'}
				<TerminalView {device} />
			{:else if activeTab === 'files'}
				<FileBrowserView {deviceId} initialPath={filesInitialPath} />
			{:else if activeTab === 'clipboard'}
				<ClipboardView {deviceId} />
			{:else if activeTab === 'popups'}
				<PopupView {deviceId} />
			{:else if activeTab === 'processes'}
				<ProcessesView {deviceId} />
			{:else if activeTab === 'services'}
				<ServicesView {deviceId} />
			{:else if activeTab === 'registry'}
				<RegistryView {deviceId} deviceOS={device.OS} />
			{:else if activeTab === 'hardware'}
				<HardwareView {deviceId} />
			{:else if activeTab === 'network'}
				<NetworkRulesView {deviceId} />
			{:else if activeTab === 'diagnostics'}
				<DiagnosticsView {deviceId} />
			{:else if activeTab === 'storage'}
				<div class="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-3">
					{#each (device.Report?.Volumes ?? []).filter((v) => v.Mount || v.Device || v.Total > 0) as v}
						<div class="rounded-md border border-border bg-surface p-4 space-y-2">
							<div class="flex items-center justify-between gap-2">
								<span class="font-semibold text-xs truncate">{v.Label ? `${v.Mount} (${v.Label})` : (v.Mount || v.Device)}</span>
								<div class="flex items-center gap-1.5">
									<Badge>{v.Format || 'disk'}</Badge>
									<Button
										size="sm"
										variant="secondary"
										onclick={() => {
											filesInitialPath = v.Mount;
											activeTab = 'files';
										}}
									>
										Browse
									</Button>
								</div>
							</div>
							<div class="text-[11px] text-muted-foreground truncate">{v.Label ? `${v.Device}, ${v.Label}` : v.Device}</div>
							<MetricBar
								label={`${formatBytes(v.Used ?? 0)} used / ${formatBytes(v.Total ?? 0)}`}
								value={v.Total > 0 ? ((v.Used ?? 0) / v.Total) * 100 : 0}
							/>
						</div>
					{:else}
						<div class="text-xs text-muted-foreground">No volumes reported.</div>
					{/each}
				</div>
			{:else if activeTab === 'apps'}
				<AppsActivityView {deviceId} />
			{:else if activeTab === 'disk'}
				<DiskActivityView {deviceId} />
			{:else if activeTab === 'screenshots'}
				<ScreenshotsViewer {deviceId} />
			{:else if activeTab === 'metrics'}
				<DeviceMetricsAuditView {deviceId} mode="metrics" />
			{:else if activeTab === 'audit'}
				<DeviceMetricsAuditView {deviceId} mode="audit" />
			{:else if activeTab === 'config'}
				<DeviceConfigPanel {deviceId} host={device.Host} online={device.Online} />
			{/if}
		</div>
	</div>
</div>
