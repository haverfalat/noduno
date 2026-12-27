<script lang="ts">
	import { trackBatch } from '$stores/bgTasks.svelte';
	import { List, LayoutGrid, Search, X, ExternalLink } from 'lucide-svelte';
	import { inventory } from '$stores/inventory.svelte';
	import { confirmDialog } from '$stores/dialog.svelte';
	import { sysMgmtCall } from '$api/session';
	import type { Device } from '$api/types';
	import Button from '$components/ui/Button.svelte';
	import Input from '$components/ui/Input.svelte';
	import Select from '$components/ui/Select.svelte';
	import DeviceInspector from '$components/devices/DeviceInspector.svelte';
	import BulkActionModal from '$components/bulk/BulkActionModal.svelte';
	import DemoCastModal from '$components/bulk/DemoCastModal.svelte';
	import BroadcastAudioModal from '$components/bulk/BroadcastAudioModal.svelte';
	import BroadcastMediaModal from '$components/bulk/BroadcastMediaModal.svelte';
	import LockModal from '$components/bulk/LockModal.svelte';
	import WebsitesModal from '$components/bulk/WebsitesModal.svelte';
	import { formatOS } from '$utils/format';
	import { openAudioWindow, openDeviceWindow } from '$utils/windows';

	function loadPref(key: string, fallback: string): string {
		try {
			return localStorage.getItem(key) ?? fallback;
		} catch {
			return fallback;
		}
	}

	function savePref(key: string, val: string) {
		try {
			localStorage.setItem(key, val);
		} catch {
			// ignore
		}
	}

	let inspectorOpen = $state(false);
	function loadSelectedIds(): Set<number> {
		try {
			const raw = sessionStorage.getItem('noduno.devices.selected');
			if (raw) return new Set((JSON.parse(raw) as number[]).filter((n) => typeof n === 'number'));
		} catch {
			// ignore
		}
		return new Set();
	}

	let query = $state('');
	let groupFilter = $state(loadPref('noduno.devices.group', 'All groups'));
	let stateFilter = $state(loadPref('noduno.devices.stateFilter', 'All states'));
	let viewMode = $state<'list' | 'grid'>(loadPref('noduno.devices.view', 'list') === 'grid' ? 'grid' : 'list');
	let selectedIds = $state<Set<number>>(loadSelectedIds());
	let activeId = $state<number | null>(Array.from(loadSelectedIds())[0] ?? null);

	$effect(() => { savePref('noduno.devices.group', groupFilter); });
	$effect(() => { savePref('noduno.devices.stateFilter', stateFilter); });
	$effect(() => { savePref('noduno.devices.view', viewMode); });
	$effect(() => {
		try {
			sessionStorage.setItem('noduno.devices.selected', JSON.stringify(Array.from(selectedIds)));
		} catch {
			// ignore
		}
	});
	let actionsOpen = $state(false);
	let bulkOpen = $state(false);
	let castOpen = $state(false);
	let broadcastAudioOpen = $state(false);
	let broadcastMediaOpen = $state(false);
	let lockOpen = $state(false);
	let websitesOpen = $state(false);
	const THUMB_STORE_KEY = 'noduno_device_thumbs_v1';
	function loadCachedThumbs(): Record<number, string> {
		if (typeof sessionStorage === 'undefined') return {};
		try {
			const raw = sessionStorage.getItem(THUMB_STORE_KEY);
			return raw ? (JSON.parse(raw) as Record<number, string>) : {};
		} catch {
			return {};
		}
	}
	function saveCachedThumbs(next: Record<number, string>) {
		if (typeof sessionStorage === 'undefined') return;
		try {
			sessionStorage.setItem(THUMB_STORE_KEY, JSON.stringify(next));
		} catch {
			// quota exceeded; ignore
		}
	}
	let thumbs = $state<Record<number, string>>(loadCachedThumbs());

	async function batchPower(label: string, op: string, powerAction = '') {
		const online = selectedDevices.filter((d) => d.Online);
		if (online.length === 0) return;
		if (!(await confirmDialog(`Execute ${label} on ${online.length} online device(s)?`))) return;
		const frame = powerAction ? { op, power_action: powerAction } : { op };
		await trackBatch(label, online.map(d => sysMgmtCall(d.ID, frame)));
	}

	const filtered = $derived(
		inventory.devices.filter((d) => {
			if (groupFilter !== 'All groups' && d.Group !== groupFilter) return false;
			if (stateFilter === 'Online' && !d.Online) return false;
			if (stateFilter === 'Offline' && d.Online) return false;
			if (stateFilter === 'Virtual Machines' && !d.Report?.vm?.detected) return false;
			if (stateFilter === 'Windows' && d.OS.toLowerCase() !== 'windows') return false;
			if (stateFilter === 'macOS' && d.OS.toLowerCase() !== 'darwin') return false;
			if (stateFilter === 'Linux' && d.OS.toLowerCase() !== 'linux') return false;
			if (stateFilter === 'Android' && d.OS.toLowerCase() !== 'android') return false;
			if (query.trim()) {
				const q = query.trim().toLowerCase();
				const hay = `${d.Host} ${d.Username} ${d.OS} ${d.Group} ${d.IP} ${d.profile_name ?? ''}`.toLowerCase();
				if (!hay.includes(q)) return false;
			}
			return true;
		})
	);

	const selectedDevices = $derived(filtered.filter((d) => selectedIds.has(d.ID)));
	const audioIds = $derived(selectedDevices.filter(d => d.Online).map(d => d.ID));
	const activeDevice = $derived(filtered.find((d) => d.ID === activeId) ?? null);

	$effect(() => {
		if (viewMode !== 'grid') return;
		let stopped = false;
		let timer: ReturnType<typeof setTimeout>;
		const poll = async () => {
			const online = inventory.devices.filter((d) => d.Online && !d.Report?.headless);
			await Promise.allSettled(
				online.map(async (d) => {
					const hasThumb = Boolean(thumbs[d.ID]);
					try {
						const resp = await sysMgmtCall<{ demo_frame?: string }>(
							d.ID,
							{
								op: 'screen.snapshot',
								snapshot_width: hasThumb ? 480 : 320,
								snapshot_quality: hasThumb ? 55 : 42
							},
							hasThumb ? 4500 : 2500
						);
						if (resp.demo_frame && !stopped) {
							const next = { ...thumbs, [d.ID]: `data:image/jpeg;base64,${resp.demo_frame}` };
							thumbs = next;
							saveCachedThumbs(next);
						}
					} catch {
						// device may not have screen permission
					}
				})
			);
			if (!stopped) timer = setTimeout(poll, 4000);
		};
		timer = setTimeout(poll, 0);
		return () => {
			stopped = true;
			clearTimeout(timer);
		};
	});

	function selectDevice(d: Device, e: MouseEvent, selecting = false) {
		e.stopPropagation();
		if (!selecting && matchMedia('(max-width: 59.999rem)').matches) {
			void openDeviceWindow(d.ID, d.Host);
			return;
		}
		const next = new Set(selectedIds);
		if (e.ctrlKey || e.metaKey || matchMedia('(max-width: 59.999rem)').matches) {
			if (next.has(d.ID)) next.delete(d.ID);
			else next.add(d.ID);
		} else {
			next.clear();
			next.add(d.ID);
		}
		selectedIds = next;
		activeId = next.has(d.ID) ? d.ID : (Array.from(next)[0] ?? null);
	}

	function clearSelection() {
		if (selectedIds.size === 0 && activeId === null) return;
		selectedIds = new Set();
		activeId = null;
	}

	function selectAll() {
		selectedIds = new Set(filtered.map((d) => d.ID));
		activeId = filtered[0]?.ID ?? null;
	}

	function handleKey(e: KeyboardEvent) {
		if (e.key === 'Escape') clearSelection();
	}
</script>

<svelte:window onkeydown={handleKey} />

<div class="flex flex-col h-full">
	<div class="devices-toolbar shrink-0 md:h-11 border-b border-border px-3 flex items-center gap-2 bg-surface">
		<div class="relative flex-1 min-w-52">
			<Search class="h-4 w-4 text-muted-foreground absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
			<Input bind:value={query} placeholder="Search computers, systems, profiles, or users..." class="pl-8" />
		</div>
		<div class="flex items-center gap-1">
			<Button variant={viewMode === 'list' ? 'default' : 'secondary'} size="sm" onclick={() => (viewMode = 'list')}>
				<List class="h-3.5 w-3.5" /> List
			</Button>
			<Button variant={viewMode === 'grid' ? 'default' : 'secondary'} size="sm" onclick={() => (viewMode = 'grid')}>
				<LayoutGrid class="h-3.5 w-3.5" /> Grid
			</Button>
		</div>
		<Button size="sm" variant="outline" onclick={selectAll}>Select all</Button>
		<Select bind:value={stateFilter}>
			<option>All states</option>
			<option>Online</option>
			<option>Offline</option>
			<option>Virtual Machines</option>
			<option>Windows</option>
			<option>macOS</option>
			<option>Linux</option>
			<option>Android</option>
		</Select>
		<Select bind:value={groupFilter}>
			<option>All groups</option>
			{#each inventory.groups as g}
				<option value={g.Name}>{g.Name}</option>
			{/each}
		</Select>
	</div>

	<div class="flex-1 min-h-0 flex overflow-hidden">
		<!-- svelte-ignore a11y_click_events_have_key_events a11y_no_static_element_interactions -->
		<div class="flex-1 min-w-0 overflow-y-auto" onclick={clearSelection}>
			{#if viewMode === 'list'}
				<table class="device-list w-full text-xs border-collapse">
					<thead class="sticky top-0 z-10 bg-surface-alt text-muted-foreground border-b border-border">
						<tr>
							<th class="text-left px-3 py-2 font-medium">Host</th>
							<th class="text-left px-3 py-2 font-medium">Status</th>
							<th class="text-left px-3 py-2 font-medium">Group</th>
							<th class="text-left px-3 py-2 font-medium">Profile</th>
							<th class="text-left px-3 py-2 font-medium">Platform</th>
							<th class="text-left px-3 py-2 font-medium">User</th>
							<th class="text-right px-3 py-2 font-medium">CPU / RAM</th>
							<th class="text-left px-3 py-2 font-medium">Last Seen</th>
						</tr>
					</thead>
					<tbody class="divide-y divide-border/60">
						{#each filtered as d (d.ID)}
							<tr
								onclick={(e) => selectDevice(d, e)}
								ondblclick={() => openDeviceWindow(d.ID, d.Host, undefined, true)}
								class={`cursor-pointer select-none transition-colors duration-75 ${selectedIds.has(d.ID) ? 'bg-primary/15' : 'hover:bg-surface-alt/60'}`}
							>
								<td class="px-3 py-2 font-medium text-foreground"><input type="checkbox" class="md:hidden mr-2" aria-label={`Select ${d.Host}`} checked={selectedIds.has(d.ID)} onclick={(e) => selectDevice(d, e, true)} />
								<button type="button" class="md:hidden underline" onclick={(e) => { e.stopPropagation(); void openDeviceWindow(d.ID, d.Host); }}>{d.Host}</button><span class="hidden md:inline">{d.Host}</span></td>
								<td class="px-3 py-2">
									<span class={d.Online ? 'text-success font-medium' : 'text-destructive font-medium'}>
										{d.Online ? 'Online' : 'Offline'}
									</span>
								</td>
								<td class="px-3 py-2 text-muted-foreground">{d.Group}</td>
								<td class="px-3 py-2">
									{#if d.profile_name}
										<span class="text-foreground">{d.profile_name} v{d.profile_version}</span>
										{#if !d.config_up_to_date}
											<span class="text-warning ml-1.5">outdated</span>
										{/if}
									{:else}
										<span class="text-muted-foreground">Default</span>
									{/if}
								</td>
								<td class="px-3 py-2 text-muted-foreground">{formatOS(d.OS)} {d.Arch}</td>
								<td class="px-3 py-2 text-muted-foreground">{d.Username || '-'}</td>
								<td class="px-3 py-2 text-right text-muted-foreground">
									{d.Report?.Metrics ? `${(d.Report.Metrics.cpu_pct ?? 0).toFixed(0)}% / ${(d.Report.Metrics.mem_pct ?? 0).toFixed(0)}%` : '-'}
								</td>
								<td class="px-3 py-2 text-muted-foreground">{d.LastSeen}</td>
							</tr>
						{:else}
							<tr><td colspan="8" class="px-3 py-12 text-center text-muted-foreground">No matching devices</td></tr>
						{/each}
					</tbody>
				</table>
			{:else}
				<div class="p-3 grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4 gap-3">
					{#each filtered as d (d.ID)}
						<!-- svelte-ignore a11y_click_events_have_key_events a11y_no_static_element_interactions -->
						<div
							onclick={(e) => selectDevice(d, e)}
							ondblclick={() => openDeviceWindow(d.ID, d.Host, undefined, true)}
							class={`rounded-md bg-surface p-2 cursor-pointer select-none border transition-colors duration-75 ${selectedIds.has(d.ID) ? 'border-primary ring-1 ring-primary' : 'border-border hover:border-muted-foreground/40'}`}
						>
							<div class="aspect-video rounded bg-background flex items-center justify-center text-xs text-muted-foreground overflow-hidden">
								{#if thumbs[d.ID]}
									<img src={thumbs[d.ID]} alt={d.Host} class="w-full h-full object-contain" />
								{:else}
									{d.Online ? 'Loading preview...' : 'Offline'}
								{/if}
							</div>
							<div class="pt-2 px-0.5 space-y-0.5">
								<div class="flex items-center justify-between gap-2">
									<input type="checkbox" aria-label={`Select ${d.Host}`} class="md:hidden" checked={selectedIds.has(d.ID)} onclick={(e) => selectDevice(d, e, true)} /><button class="font-medium text-xs truncate md:hidden underline" onclick={(e) => { e.stopPropagation(); void openDeviceWindow(d.ID, d.Host); }}>{d.Host}</button><span class="hidden md:inline font-medium text-xs truncate">{d.Host}</span>
									<span class={`text-xs font-medium shrink-0 ${d.Online ? 'text-success' : 'text-destructive'}`}>
										{d.Online ? 'Online' : 'Offline'}
									</span>
								</div>
								<div class="text-[11px] text-muted-foreground truncate tabular-nums">
									{formatOS(d.OS)}, CPU {d.Report?.Metrics ? `${(d.Report.Metrics.cpu_pct ?? 0).toFixed(0)}%` : '-'}, RAM {d.Report?.Metrics ? `${(d.Report.Metrics.mem_pct ?? 0).toFixed(0)}%` : '-'}
								</div>
							</div>
						</div>
					{/each}
				</div>
			{/if}
		</div>

		<div class="hidden md:contents"><DeviceInspector device={activeDevice} /></div>
		{#if inspectorOpen && activeDevice}
			<div class="fixed inset-0 z-40 bg-black/60 flex justify-end md:hidden">
				<div class="w-full max-w-sm h-full bg-surface flex flex-col overflow-hidden">
					<div class="shrink-0 h-11 px-3 border-b border-border flex items-center justify-between">
						<span class="text-xs font-semibold">{activeDevice.Host}</span>
						<button type="button" class="p-1 text-muted-foreground hover:text-foreground" onclick={() => (inspectorOpen = false)} aria-label="Close inspector">
							<X class="h-4 w-4" />
						</button>
					</div>
					<div class="flex-1 min-h-0 overflow-auto">
						<DeviceInspector device={activeDevice} />
					</div>
				</div>
			</div>
		{/if}
	</div>

	{#if selectedIds.size > 0}
		<div class="md:hidden shrink-0 flex items-center justify-between gap-2 border-t border-border bg-surface px-3 py-2 text-xs">
			<button type="button" class="font-medium text-foreground" aria-expanded={actionsOpen} onclick={() => actionsOpen = !actionsOpen}>{selectedIds.size} selected - {actionsOpen ? 'Hide actions' : 'Actions'}</button>
			<div class="flex items-center gap-3">
				{#if activeDevice}
					<button type="button" class="font-medium text-primary" onclick={() => (inspectorOpen = true)}>Details</button>
				{/if}
				<button type="button" class="text-muted-foreground" onclick={clearSelection}>Clear</button>
			</div>
		</div>
		<div class={`shrink-0 border-t border-border bg-surface px-3 py-2 flex-wrap max-h-[34dvh] overflow-auto items-center gap-1.5 ${actionsOpen ? 'flex' : 'hidden md:flex'}`}>
			<span class="text-xs font-medium text-foreground mr-1 tabular-nums">{selectedIds.size} selected</span>
			<Button size="sm" variant="default" onclick={() => (bulkOpen = true)}>Bulk Action</Button>
			<Button size="sm" variant="secondary" onclick={() => (lockOpen = true)}>Restrictions</Button>
			<Button size="sm" variant="secondary" onclick={() => (castOpen = true)}>Cast Screen</Button>
			<Button size="sm" variant="secondary" onclick={() => (websitesOpen = true)}>Websites</Button>
			<Button size="sm" variant="secondary" onclick={() => (broadcastAudioOpen = true)}>Broadcast Audio</Button>
			<Button size="sm" disabled={!audioIds.length} onclick={() => openAudioWindow(audioIds)}>Audio Controls</Button>
			<Button size="sm" variant="secondary" onclick={() => (broadcastMediaOpen = true)}>Broadcast Media</Button>
			<Button size="sm" variant="outline" onclick={() => batchPower('Restart Agent', 'agent.restart')}>Restart Agent</Button>
			<Button size="sm" variant="destructive" onclick={() => batchPower('Shut Down', 'power.action', 'shutdown')}>Shut Down</Button>
			{#if activeDevice}
				<span class="h-4 w-px bg-border mx-1"></span>
				<Button size="sm" variant="outline" onclick={() => openDeviceWindow(activeDevice.ID, activeDevice.Host, undefined, true)}>
					<ExternalLink class="h-3.5 w-3.5" /> <span class="md:hidden">Open device</span><span class="hidden md:inline">New Window</span>
				</Button>
			{/if}
			<Button size="sm" variant="ghost" onclick={clearSelection} class="ml-auto">
				<X class="h-3.5 w-3.5" /> Clear
			</Button>
		</div>
	{/if}
</div>

<BulkActionModal bind:open={bulkOpen} targets={selectedDevices} onclose={() => (bulkOpen = false)} />
<DemoCastModal bind:open={castOpen} targets={selectedDevices} onclose={() => (castOpen = false)} />
<BroadcastAudioModal bind:open={broadcastAudioOpen} targets={selectedDevices} onclose={() => (broadcastAudioOpen = false)} />
<BroadcastMediaModal bind:open={broadcastMediaOpen} targets={selectedDevices} onclose={() => (broadcastMediaOpen = false)} />
<LockModal bind:open={lockOpen} targets={selectedDevices} onclose={() => (lockOpen = false)} />
<WebsitesModal bind:open={websitesOpen} targets={selectedDevices} onclose={() => (websitesOpen = false)} />
