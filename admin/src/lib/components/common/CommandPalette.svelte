<script lang="ts">
	import { goto } from '$app/navigation';
	import { base } from '$app/paths';
	import { Search } from 'lucide-svelte';
	import { inventory } from '$stores/inventory.svelte';
	import Modal from '$components/ui/Modal.svelte';
	import Input from '$components/ui/Input.svelte';
	import { openDeviceWindow } from '$utils/windows';

	let open = $state(false);
	let query = $state('');

	const pages = [
		{ label: 'Devices', run: () => goto(`${base}/devices`) },
		{ label: 'Groups', run: () => goto(`${base}/groups`) },
		{ label: 'Agent Profiles', run: () => goto(`${base}/profiles`) },
		{ label: 'Bulk Jobs', run: () => goto(`${base}/bulk`) },
		{ label: 'Schedules', run: () => goto(`${base}/schedules`) },
		{ label: 'Exports', run: () => goto(`${base}/exports`) },
		{ label: 'Updates & Releases', run: () => goto(`${base}/updates`) },
		{ label: 'Audit Log', run: () => goto(`${base}/audit`) },
		{ label: 'Access Control (IAM)', run: () => goto(`${base}/iam`) }
	];

	const matches = $derived.by(() => {
		const q = query.trim().toLowerCase();
		const items = [
			...pages.map((p) => ({ label: `Page: ${p.label}`, run: p.run })),
			...inventory.devices.map((d) => ({
				label: `Device: ${d.Host} (${d.Group})`,
				run: () => openDeviceWindow(d.ID, d.Host, undefined, false)
			}))
		];
		return q ? items.filter((i) => i.label.toLowerCase().includes(q)).slice(0, 12) : items.slice(0, 12);
	});

	function handleKey(e: KeyboardEvent) {
		if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
			e.preventDefault();
			open = !open;
			query = '';
		}
	}
</script>

<svelte:window onkeydown={handleKey} />

<Modal bind:open title="Command Palette (Ctrl+K)" widthClass="max-w-lg" onclose={() => (open = false)}>
	<div class="space-y-3">
		<div class="relative">
			<Search class="h-4 w-4 text-muted-foreground absolute left-2.5 top-1/2 -translate-y-1/2" />
			<Input bind:value={query} placeholder="Jump to page or device..." class="pl-8" autofocus />
		</div>
		<div class="space-y-0.5 max-h-72 overflow-y-auto">
			{#each matches as m}
				<button
					type="button"
					onclick={() => {
						open = false;
						m.run();
					}}
					class="w-full text-left px-3 py-2 rounded-md text-xs hover:bg-surface-alt cursor-pointer"
				>
					{m.label}
				</button>
			{:else}
				<div class="py-6 text-center text-xs text-muted-foreground">No matches</div>
			{/each}
		</div>
	</div>
</Modal>
