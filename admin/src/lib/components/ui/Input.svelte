<script lang="ts">
	import type { HTMLInputAttributes } from 'svelte/elements';
	import { cn } from '$utils/cn';

	interface Props extends HTMLInputAttributes {
		value?: string | number;
	}

	let { value = $bindable(''), class: className = '', ...rest }: Props = $props();
</script>

<input
	bind:value
	class={cn(
		'h-8.5 w-full rounded-[4px] border border-border bg-background/80 px-2 text-[13px] leading-normal text-foreground placeholder:text-muted-foreground/75 focus:outline-none focus:border-primary focus:ring-1 focus:ring-primary/40 disabled:opacity-50',
		className
	)}
	{...rest}
/>
