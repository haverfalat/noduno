<script lang="ts">
	import { RefreshCw, Disc, Usb, Battery, Thermometer } from 'lucide-svelte';
	import { sysMgmtCall } from '$api/session';
	import Button from '$components/ui/Button.svelte';

	interface HardwareInv {
		usb?: { id: string; name: string; vendor?: string; product?: string; mount_point?: string }[];
		optical?: { id: string; name: string; media_status: string; can_eject: boolean }[];
		battery?: { present: boolean; percent: number; charging: boolean; health?: string };
		sensors?: { name: string; temp_c: number }[];
	}

	interface Props {
		deviceId: number;
	}

	let { deviceId }: Props = $props();
	let hw = $state<HardwareInv | null>(null);
	let loading = $state(false);
	let status = $state('');

	async function load() {
		loading = true;
		status = '';
		try {
			const resp = await sysMgmtCall<{ hardware?: HardwareInv }>(deviceId, { op: 'hw.list' });
			hw = resp.hardware ?? {};
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		} finally {
			loading = false;
		}
	}

	async function ejectDrive(id: string) {
		await sysMgmtCall(deviceId, { op: 'hw.eject', drive_id: id });
		await load();
	}

	$effect(() => {
		if (deviceId) load();
	});
</script>

<div class="space-y-4">
	<div class="flex items-center gap-2">
		<Button size="sm" variant="ghost" onclick={load} disabled={loading}>
			<RefreshCw class={`h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`} /> Refresh Hardware
		</Button>
		{#if status}<span class="text-xs text-destructive">{status}</span>{/if}
	</div>

	<div class="grid grid-cols-1 lg:grid-cols-2 gap-4">
		<div class="rounded-md border border-border bg-surface p-4 space-y-2 text-xs">
			<div class="flex items-center gap-2 font-semibold text-sm"><Usb class="h-4 w-4 text-primary" /> USB Devices</div>
			{#each hw?.usb ?? [] as u}
				<div class="border-t border-border/50 pt-1.5 flex justify-between gap-2">
					<span class="font-medium truncate">{u.name}</span>
					<span class="text-muted-foreground font-mono text-[11px]">{u.mount_point || u.id}</span>
				</div>
			{:else}
				<div class="text-muted-foreground">No USB devices reported.</div>
			{/each}
		</div>

		<div class="rounded-md border border-border bg-surface p-4 space-y-2 text-xs">
			<div class="flex items-center gap-2 font-semibold text-sm"><Disc class="h-4 w-4 text-primary" /> Optical Drives</div>
			{#each hw?.optical ?? [] as o}
				<div class="border-t border-border/50 pt-1.5 flex items-center justify-between gap-2">
					<span>{o.name} ({o.media_status})</span>
					{#if o.can_eject}
						<Button size="sm" variant="secondary" onclick={() => ejectDrive(o.id)}>Eject</Button>
					{/if}
				</div>
			{:else}
				<div class="text-muted-foreground">No optical drives detected.</div>
			{/each}
		</div>

		<div class="rounded-md border border-border bg-surface p-4 space-y-2 text-xs">
			<div class="flex items-center gap-2 font-semibold text-sm"><Battery class="h-4 w-4 text-success" /> Battery</div>
			{#if hw?.battery?.present}
				<div>Charge: {hw.battery.percent}% ({hw.battery.charging ? 'Charging' : 'On battery'})</div>
				{#if hw.battery.health}<div>Health: {hw.battery.health}</div>{/if}
			{:else}
				<div class="text-muted-foreground">No battery present.</div>
			{/if}
		</div>

		<div class="rounded-md border border-border bg-surface p-4 space-y-2 text-xs">
			<div class="flex items-center gap-2 font-semibold text-sm"><Thermometer class="h-4 w-4 text-warning" /> Sensors</div>
			{#each hw?.sensors ?? [] as s}
				<div class="flex justify-between"><span>{s.name}</span><span class="font-mono">{s.temp_c.toFixed(1)} °C</span></div>
			{:else}
				<div class="text-muted-foreground">No temperature sensors reported.</div>
			{/each}
		</div>
	</div>
</div>
