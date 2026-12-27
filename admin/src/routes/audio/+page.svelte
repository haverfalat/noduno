<script lang="ts">
	import { page } from '$app/stores';
	import { base } from '$app/paths';
	import { inventory } from '$stores/inventory.svelte';
	import AudioControlRig from '$components/remote/AudioControlRig.svelte';

	const selected = $derived(new Set($page.url.searchParams.get('ids')?.split(',').map(Number)));
	const devices = $derived(inventory.devices.filter(d => selected.has(d.ID)));
</script>

<div class="h-full overflow-y-auto">
	<header class="flex items-center gap-3 border-b border-border bg-surface px-4 py-3 text-xs">
		<a class="text-primary" href={base + '/devices'}>Devices</a>
		<h1 class="font-semibold">Audio controls ({devices.length})</h1>
	</header>
	<div class="space-y-5 p-4">
		<p class="text-xs text-muted-foreground">Choose Listen for each source. Keep this window open while you work in the console.</p>
		{#each devices as device (device.ID)}
			<section class="space-y-2">
				<h2 class="text-sm font-semibold">{device.Host}</h2>
				<AudioControlRig
					deviceId={device.ID}
					deviceHost={device.Host}
					inputs={device.Report?.Audio?.Inputs ?? []}
					outputs={device.Report?.Audio?.Outputs ?? []}
					compact
				/>
			</section>
		{/each}
	</div>
</div>
