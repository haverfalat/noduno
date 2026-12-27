<script lang="ts">
	import { Volume2, RefreshCw } from 'lucide-svelte';
	import { startTalkback } from '$lib/media/talk';
	import type { Device } from '$api/types';
	import { listLocalMicrophones } from '$utils/media';
	import Button from '$components/ui/Button.svelte';
	import Select from '$components/ui/Select.svelte';
	import Modal from '$components/ui/Modal.svelte';

	interface Props {
		open: boolean;
		targets: Device[];
		onclose: () => void;
	}

	let { open = $bindable(), targets, onclose }: Props = $props();
	let localMics = $state<{ deviceId: string; label: string }[]>([]);
	let selectedMic = $state('');
	let targetOutput = $state<'default' | 'all'>('default');
	let busy = $state(false);
	let mode = $state<'mic' | 'system'>('mic');
	let status = $state('Ready to broadcast audio.');

	const onlineTargets = $derived(targets.filter((d) => d.Online));

	async function loadMics() {
		localMics = await listLocalMicrophones();
	}

	async function startBroadcast() {
		if (busy || !onlineTargets.length) return;
		busy = true;
		try {
			await startTalkback({ targets: onlineTargets, mode, mic: selectedMic, output: targetOutput });
			status = 'Ready to broadcast audio.';
			onclose();
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		} finally {
			busy = false;
		}
	}

	$effect(() => {
		if (open) void loadMics();
	});
</script>

<Modal bind:open title={`Broadcast Audio (${onlineTargets.length} devices)`} widthClass="max-w-lg" {onclose}>
	<div class="space-y-4">
		<div class="space-y-1.5">
			<div class="flex items-center justify-between">
				<span class="text-xs text-muted-foreground">Local Source</span>
				<Button size="sm" variant="ghost" onclick={loadMics}><RefreshCw class="h-3.5 w-3.5" /></Button>
			</div>
			<Select bind:value={mode} disabled={busy}>
				<option value="mic">Microphone</option>
				<option value="system">System audio</option>
			</Select>
			{#if mode === 'mic'}
				<Select bind:value={selectedMic} disabled={busy}>
					<option value="">Default Local Microphone</option>
					{#each localMics as m (m.deviceId)}<option value={m.deviceId}>{m.label}</option>{/each}
				</Select>
			{/if}
		</div>
		<label class="block space-y-1.5 text-xs">
			<span class="text-muted-foreground">Remote Output</span>
			<Select bind:value={targetOutput} disabled={busy}>
				<option value="default">Default Remote Output</option>
				<option value="all">All Remote Outputs</option>
			</Select>
		</label>
		<div class="space-y-1.5">
			<div class="text-xs text-muted-foreground">{status}</div>
		</div>
	</div>
	{#snippet footer()}
		<Button variant="ghost" onclick={onclose}>Close</Button>
		<Button variant="default" onclick={startBroadcast} disabled={busy || !onlineTargets.length}>
			<Volume2 class="h-3.5 w-3.5" /> {busy ? 'Starting...' : 'Start Broadcast'}
		</Button>
	{/snippet}
</Modal>
