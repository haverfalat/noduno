<script lang="ts">
	import type { Snippet } from 'svelte';
	import type { HTMLButtonAttributes } from 'svelte/elements';
	import { cn } from '$utils/cn';

	interface Props extends HTMLButtonAttributes {
		variant?: 'default' | 'secondary' | 'outline' | 'ghost' | 'destructive';
		size?: 'sm' | 'md' | 'icon';
		children?: Snippet;
	}

	let {
		variant = 'secondary',
		size = 'md',
		class: className = '',
		children,
		type = 'button',
		...rest
	}: Props = $props();

	const variants: Record<string, string> = {
		default: 'bg-primary text-primary-foreground border border-primary hover:bg-primary/90 active:bg-primary/80',
		secondary: 'bg-surface-alt text-foreground border border-border hover:bg-surface-alt/80 active:bg-surface-alt/70',
		outline: 'bg-transparent text-foreground border border-border hover:bg-surface-alt active:bg-surface-alt/80',
		ghost: 'bg-transparent text-muted-foreground border border-transparent hover:text-foreground hover:bg-surface-alt/80 active:bg-surface-alt',
		destructive: 'bg-destructive text-destructive-foreground border border-destructive hover:bg-destructive/90 active:bg-destructive/80'
	};

	const sizes: Record<string, string> = {
		sm: 'h-7.5 px-2.5 text-xs gap-1.5',
		md: 'h-8.5 px-3.5 text-[13px] gap-1.5',
		icon: 'h-8 w-8 p-0'
	};
</script>

<button
	{type}
	class={cn(
		'inline-flex items-center justify-center font-medium rounded-[4px] transition-colors duration-75 cursor-default disabled:opacity-40 disabled:pointer-events-none select-none whitespace-nowrap [&>svg]:shrink-0 [&>svg]:block',
		variants[variant],
		sizes[size],
		className
	)}
	{...rest}
>
	{@render children?.()}
</button>
