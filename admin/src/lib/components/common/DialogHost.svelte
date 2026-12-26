<script lang="ts">
	import { dialogStore } from '$stores/dialog.svelte';
	import Modal from '$components/ui/Modal.svelte';
	import Button from '$components/ui/Button.svelte';
	import Input from '$components/ui/Input.svelte';

	let inputVal = $state('');

	$effect(() => {
		if (dialogStore.current?.kind === 'prompt') {
			inputVal = dialogStore.current.defaultValue;
		}
	});

	function cancel() {
		if (!dialogStore.current) return;
		dialogStore.finish(dialogStore.current.kind === 'prompt' ? null : false);
	}

	function submit() {
		if (!dialogStore.current) return;
		dialogStore.finish(dialogStore.current.kind === 'prompt' ? inputVal : true);
	}
</script>

{#if dialogStore.current}
	<Modal open={true} title={dialogStore.current.title} widthClass="max-w-md" onclose={cancel}>
		<form
			class="space-y-3"
			onsubmit={(e) => {
				e.preventDefault();
				submit();
			}}
		>
			<p class="text-xs text-foreground leading-relaxed">{dialogStore.current.message}</p>
			{#if dialogStore.current.kind === 'prompt'}
				<Input bind:value={inputVal} autofocus />
			{/if}
		</form>
		{#snippet footer()}
			<Button variant="ghost" onclick={cancel}>Cancel</Button>
			<Button variant="default" onclick={submit}>
				{dialogStore.current?.kind === 'prompt' ? 'OK' : 'Confirm'}
			</Button>
		{/snippet}
	</Modal>
{/if}
