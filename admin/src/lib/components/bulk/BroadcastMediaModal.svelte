<script lang="ts">
	import type { Device } from '$api/types';
	import Modal from '$components/ui/Modal.svelte';
	import MediaPlayerView from '$components/remote/MediaPlayerView.svelte';

	let { open = $bindable(), targets, onclose }: {
		open: boolean;
		targets: Device[];
		onclose: () => void;
	} = $props();
</script>

<Modal bind:open title="Broadcast media" widthClass="max-w-3xl" {onclose}>
	<MediaPlayerView {targets} onstarted={onclose} />
</Modal>
