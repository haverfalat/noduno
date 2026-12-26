<script lang="ts">
	import type { Snippet } from 'svelte';
	import { cn } from '$utils/cn';

	interface Props {
		variant?: 'default' | 'success' | 'warning' | 'destructive' | 'muted';
		class?: string;
		children?: Snippet;
	}

	let { variant = 'muted', class: className = '', children }: Props = $props();

	const variants: Record<string, string> = {
		default: 'text-primary',
		success: 'text-success',
		warning: 'text-warning',
		destructive: 'text-destructive',
		muted: 'text-muted-foreground'
	};
</script>

<span class={cn('inline-flex items-center text-xs font-medium', variants[variant], className)}>
	{@render children?.()}
</span>
