<script lang="ts">
	import { Check, Copy } from 'lucide-svelte';
	import Button from '$components/ui/Button.svelte';
	import Input from '$components/ui/Input.svelte';

	interface Props {
		value: string;
		label?: string;
	}

	let { value, label = '' }: Props = $props();
	let copied = $state(false);

	async function copy() {
		try {
			await navigator.clipboard.writeText(value);
			copied = true;
			setTimeout(() => (copied = false), 1800);
		} catch {
			// clipboard unavailable
		}
	}
</script>

<div class="space-y-1">
	{#if label}
		<div class="text-xs font-medium text-muted-foreground">{label}</div>
	{/if}
	<div class="flex items-center gap-2">
		<Input readonly {value} class="font-mono text-[11px]" />
		<Button variant="secondary" onclick={copy} class="shrink-0">
			{#if copied}
				<Check class="h-3.5 w-3.5 text-success" />
				Copied
			{:else}
				<Copy class="h-3.5 w-3.5" />
				Copy
			{/if}
		</Button>
	</div>
</div>
