<script lang="ts">
	import type { InputDevice, OutputDevice } from '$api/types';
	import AudioListenCard from './AudioListenCard.svelte';
	import AudioTalkbackCard from './AudioTalkbackCard.svelte';

	interface Props {
		deviceId: number;
		deviceHost?: string;
		inputs?: InputDevice[];
		outputs?: OutputDevice[];
		compact?: boolean;
		autoRecord?: boolean;
		onSave?: (msg: string) => void;
	}

	let {
		deviceId,
		deviceHost = '',
		inputs = [],
		outputs = [],
		compact = false,
		autoRecord = false,
		onSave
	}: Props = $props();

	let micCard = $state<{ setAutoRecord: (on: boolean) => void } | null>(null);
	let sysCard = $state<{ setAutoRecord: (on: boolean) => void } | null>(null);

	export function setAutoRecord(on: boolean) {
		micCard?.setAutoRecord(on);
		sysCard?.setAutoRecord(on);
	}
</script>

{#if compact}
	<div class="grid grid-cols-1 lg:grid-cols-3 gap-3">
		<AudioListenCard
			bind:this={micCard}
			{deviceId}
			{deviceHost}
			source="mic"
			initialInputs={inputs}
			initialOutputs={outputs}
			compact
			{autoRecord}
			{onSave}
		/>
		<AudioListenCard
			bind:this={sysCard}
			{deviceId}
			{deviceHost}
			source="output"
			initialInputs={inputs}
			initialOutputs={outputs}
			compact
			{autoRecord}
			{onSave}
		/>
		<AudioTalkbackCard {deviceId} {deviceHost} remoteOutputs={outputs} compact />
	</div>
{:else}
	<div class="space-y-4">
		<div class="grid grid-cols-1 lg:grid-cols-2 gap-4">
			<AudioListenCard
				bind:this={micCard}
				{deviceId}
				{deviceHost}
				source="mic"
				initialInputs={inputs}
				initialOutputs={outputs}
				{onSave}
			/>
			<AudioListenCard
				bind:this={sysCard}
				{deviceId}
				{deviceHost}
				source="output"
				initialInputs={inputs}
				initialOutputs={outputs}
				{onSave}
			/>
		</div>
		<AudioTalkbackCard {deviceId} {deviceHost} remoteOutputs={outputs} />
	</div>
{/if}
