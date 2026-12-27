<script lang="ts">
	import { Camera, Circle } from 'lucide-svelte';
	import type { Device } from '$api/types';
	import Button from '$components/ui/Button.svelte';
	import RemoteDesktopView from './RemoteDesktopView.svelte';
	import CameraView from './CameraView.svelte';
	import AudioControlRig from './AudioControlRig.svelte';

	interface Props {
		device: Device;
	}

	let { device }: Props = $props();
	const deviceId = $derived(device.ID);
	const deviceHost = $derived(device.Host);

	let autoSave = $state(false);
	let status = $state('');

	let screenRef = $state<{ snapshot: () => boolean; setRecording: (on: boolean) => void } | null>(null);
	let camRef = $state<{ snapshot: () => boolean; setRecording: (on: boolean) => void } | null>(null);
	let audioRef = $state<{ setAutoRecord: (on: boolean) => void } | null>(null);

	function onSave(msg: string) {
		status = msg;
	}

	function toggleAutoSave() {
		autoSave = !autoSave;
		screenRef?.setRecording(autoSave);
		camRef?.setRecording(autoSave);
		audioRef?.setAutoRecord(autoSave);
		status = autoSave
			? 'Auto-Save ON: recording Screen, Camera, Remote Mic & System Audio'
			: 'Auto-Save OFF: saved active recordings';
	}

	function snapshotAll() {
		const sOk = screenRef?.snapshot() ?? false;
		const cOk = camRef?.snapshot() ?? false;
		if (sOk || cOk) {
			status = `Captured snapshots (${[sOk ? 'Screen' : '', cOk ? 'Camera' : ''].filter(Boolean).join(' + ')})`;
		} else {
			status = 'No active frames to snapshot yet';
		}
	}
</script>

<div class="space-y-3">
	<div class="flex flex-wrap items-center gap-2">
		<Button size="sm" variant={autoSave ? 'destructive' : 'default'} onclick={toggleAutoSave}>
			<Circle class="h-3 w-3 fill-current" /> Auto-Save: {autoSave ? 'ON' : 'OFF'}
		</Button>

		<Button size="sm" variant="secondary" onclick={snapshotAll}>
			<Camera class="h-3.5 w-3.5" /> Snapshot All
		</Button>

		{#if status}
			<span class="text-xs text-muted-foreground ml-auto truncate max-w-md">{status}</span>
		{/if}
	</div>

	<div class="grid grid-cols-1 xl:grid-cols-2 gap-3">
		<RemoteDesktopView
			bind:this={screenRef}
			{deviceId}
			{deviceHost}
			compact
			showSysAudio={false}
			{onSave}
		/>
		<CameraView
			bind:this={camRef}
			{deviceId}
			{deviceHost}
			compact
			{onSave}
		/>
	</div>

	<AudioControlRig
		bind:this={audioRef}
		{deviceId}
		{deviceHost}
		inputs={device.Report?.Audio?.Inputs ?? []}
		outputs={device.Report?.Audio?.Outputs ?? []}
		compact
		{onSave}
	/>
</div>
