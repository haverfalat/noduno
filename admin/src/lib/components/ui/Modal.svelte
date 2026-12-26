<script lang="ts">
	import type { Snippet } from 'svelte';
	import { X } from 'lucide-svelte';
	import { cn } from '$utils/cn';

	interface Props {
		open: boolean;
		title: string;
		subtitle?: string;
		widthClass?: string;
		onclose: () => void;
		children?: Snippet;
		footer?: Snippet;
	}

	let {
		open = $bindable(false),
		title,
		subtitle = '',
		widthClass = 'max-w-xl',
		onclose,
		children,
		footer
	}: Props = $props();

	function handleKey(e: KeyboardEvent) {
		if (open && e.key === 'Escape') onclose();
	}
</script>

<svelte:window onkeydown={handleKey} />

{#if open}
	<div
		class="fixed inset-0 z-50 flex items-center justify-center bg-black/55 p-4"
		role="dialog"
		aria-modal="true"
	>
		<button
			type="button"
			aria-label="Close backdrop"
			class="fixed inset-0 cursor-default"
			onclick={onclose}
		></button>
		<div
			class={cn(
				'relative z-10 w-full rounded-[6px] border border-border bg-surface shadow-[0_18px_48px_rgba(0,0,0,0.45)] flex flex-col max-h-[88vh] overflow-hidden',
				widthClass
			)}
		>
			<div class="flex items-center justify-between gap-3 border-b border-border bg-surface-alt/35 px-4 py-2.5">
				<div class="min-w-0">
					<h2 class="text-[13px] font-semibold text-foreground truncate">{title}</h2>
					{#if subtitle}
						<p class="text-xs text-muted-foreground mt-0.5">{subtitle}</p>
					{/if}
				</div>
				<button
					type="button"
					onclick={onclose}
					class="rounded-[4px] p-1 text-muted-foreground hover:bg-surface-alt hover:text-foreground cursor-default"
				>
					<X class="h-4 w-4" />
				</button>
			</div>
			<div class="overflow-y-auto p-4 flex-1">
				{@render children?.()}
			</div>
			{#if footer}
				<div class="flex items-center justify-end gap-2 border-t border-border bg-surface-alt/25 px-4 py-2.5">
					{@render footer()}
				</div>
			{/if}
		</div>
	</div>
{/if}
