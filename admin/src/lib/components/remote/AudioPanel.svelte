<script lang="ts">
	import { Volume2, VolumeX, RefreshCw } from 'lucide-svelte';
	import { devicesApi } from '$api/endpoints';
	import type { Device } from '$api/types';
	import { inventory } from '$stores/inventory.svelte';
	import Button from '$components/ui/Button.svelte';
	import { openAudioWindow } from '$utils/windows';
	import AudioControlRig from './AudioControlRig.svelte';

	interface Props {
		device: Device;
	}

	let { device }: Props = $props();
	let status = $state('');
	let refreshing = $state(false);

	async function send(payload: { Output?: string; Input?: string; Default?: boolean; Volume?: number; Muted?: boolean }) {
		status = 'Applying audio change...';
		try {
			await devicesApi.setAudio(device.ID, payload);
			status = 'Audio setting applied.';
			setTimeout(() => void inventory.refresh(), 500);
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		}
	}

	async function refreshDeviceAudio() {
		refreshing = true;
		try {
			await inventory.refresh();
			status = 'Audio device inventory refreshed.';
		} finally {
			refreshing = false;
		}
	}
</script>

<div class="space-y-4">
	<div class="flex items-center justify-between gap-2 text-xs">
		<span class="text-muted-foreground">Listening ends when you leave this view.</span>
		<Button size="sm" onclick={() => openAudioWindow([device.ID])}>Open Audio Window</Button>
	</div>
	<AudioControlRig
		deviceId={device.ID}
		deviceHost={device.Host}
		inputs={device.Report?.Audio?.Inputs ?? []}
		outputs={device.Report?.Audio?.Outputs ?? []}
	/>

	<div class="grid grid-cols-1 md:grid-cols-2 gap-4">
		<div class="rounded-md border border-border bg-surface overflow-hidden">
			<div class="px-3.5 py-2 border-b border-border flex items-center justify-between gap-2">
				<span class="text-xs font-semibold">Output Devices</span>
				<div class="flex items-center gap-2 min-w-0">
					{#if status}<span class="text-[11px] text-success truncate">{status}</span>{/if}
					<Button size="sm" variant="ghost" onclick={refreshDeviceAudio} disabled={refreshing} title="Refresh audio devices">
						<RefreshCw class={`h-3.5 w-3.5 ${refreshing ? 'animate-spin' : ''}`} /> Refresh
					</Button>
				</div>
			</div>
			<div class="divide-y divide-border/70">
				{#each device.Report?.Audio?.Outputs ?? [] as out (out.ID)}
					<div class="px-3.5 py-2.5 space-y-2">
						<div class="flex items-center justify-between gap-2">
							<span class="text-xs font-medium truncate" title={out.Name}>{out.Name}</span>
							{#if out.Default}
								<span class="text-[11px] font-medium text-success shrink-0">Default</span>
							{:else}
								<Button size="sm" variant="ghost" onclick={() => send({ Output: out.ID, Default: true })}>Set Default</Button>
							{/if}
						</div>
						<div class="flex items-center gap-2">
							<span class="text-xs w-9 text-muted-foreground tabular-nums">{out.Volume ?? '-'}%</span>
							<input
								type="range"
								min="0"
								max="100"
								value={out.Volume ?? 0}
								disabled={!out.Adjustable}
								onchange={(e) => send({ Output: out.ID, Volume: Number((e.target as HTMLInputElement).value) })}
								class="flex-1 accent-primary"
							/>
							<Button
								size="sm"
								variant={out.Muted ? 'destructive' : 'secondary'}
								disabled={!out.Mutable}
								onclick={() => send({ Output: out.ID, Muted: !out.Muted })}
							>
								{#if out.Muted}
									<VolumeX class="h-3.5 w-3.5" /> Unmute
								{:else}
									<Volume2 class="h-3.5 w-3.5" /> Mute
								{/if}
							</Button>
						</div>
					</div>
				{:else}
					<div class="px-3.5 py-6 text-xs text-muted-foreground">No output devices reported.</div>
				{/each}
			</div>
		</div>

		<div class="rounded-md border border-border bg-surface overflow-hidden">
			<div class="px-3.5 py-2 border-b border-border text-xs font-semibold">Input Devices</div>
			<div class="divide-y divide-border/70">
				{#each device.Report?.Audio?.Inputs ?? [] as inp (inp.ID)}
					<div class="px-3.5 py-2.5 flex items-center justify-between gap-2">
						<div class="min-w-0">
							<div class="text-xs font-medium truncate" title={inp.Name}>{inp.Name}</div>
							<div class="text-[11px] text-muted-foreground tabular-nums">{inp.SampleRate} Hz, {inp.Channels} ch</div>
						</div>
						{#if inp.Default}
							<span class="text-[11px] font-medium text-success shrink-0">Default</span>
						{:else}
							<Button size="sm" variant="ghost" onclick={() => send({ Input: inp.ID, Default: true })}>Set Default</Button>
						{/if}
					</div>
				{:else}
					<div class="px-3.5 py-6 text-xs text-muted-foreground">No input devices reported.</div>
				{/each}
			</div>
		</div>
	</div>
</div>
