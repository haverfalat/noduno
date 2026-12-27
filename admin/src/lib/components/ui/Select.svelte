<script lang="ts">
	import type { Snippet } from 'svelte';
	import type { HTMLSelectAttributes } from 'svelte/elements';
	import { cn } from '$utils/cn';

	interface Props extends HTMLSelectAttributes {
		value?: string | number;
		children?: Snippet;
	}

	let { value = $bindable(''), class: className = '', children, ...rest }: Props = $props();
</script>

<select
	bind:value
	class={cn(
		'h-8.5 rounded-[4px] border border-border bg-background/80 pl-1 pr-1 text-left text-[13px] leading-normal text-foreground focus:outline-none focus:border-primary focus:ring-1 focus:ring-primary/40 disabled:opacity-50 cursor-default',
		className
	)}
	{...rest}
>
	{@render children?.()}
</select>
