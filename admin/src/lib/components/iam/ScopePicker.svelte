<script lang="ts">
	import { inventory } from '$stores/inventory.svelte';
	import Select from '$components/ui/Select.svelte';

	interface Props {
		scopeType: string;
		scopeId: string;
		allowDevice?: boolean;
	}

	let {
		scopeType = $bindable('global'),
		scopeId = $bindable(''),
		allowDevice = true
	}: Props = $props();

	function handleTypeChange() {
		if (scopeType === 'global') {
			scopeId = '';
		} else if (scopeType === 'device_group') {
			scopeId = inventory.groups[0]?.Name ?? '';
		} else if (scopeType === 'device') {
			scopeId = inventory.devices[0] ? String(inventory.devices[0].ID) : '';
		}
	}
</script>

<div class="grid grid-cols-2 gap-2">
	<Select bind:value={scopeType} onchange={handleTypeChange} class="w-full">
		<option value="global">Global (All Devices)</option>
		<option value="device_group">Device Group</option>
		{#if allowDevice}
			<option value="device">Single Device</option>
		{/if}
	</Select>

	{#if scopeType === 'device_group'}
		<Select bind:value={scopeId} class="w-full">
			{#each inventory.groups as g (g.Name)}
				<option value={g.Name}>{g.Name}</option>
			{:else}
				<option value="">(No device groups)</option>
			{/each}
		</Select>
	{:else if scopeType === 'device'}
		<Select bind:value={scopeId} class="w-full">
			{#each inventory.devices as d (d.ID)}
				<option value={String(d.ID)}>{d.Host} (#{d.ID})</option>
			{:else}
				<option value="">(No devices)</option>
			{/each}
		</Select>
	{:else}
		<Select value="" disabled class="w-full">
			<option value="">All / Global</option>
		</Select>
	{/if}
</div>
