<script lang="ts">
	import { cn } from '$utils/cn';

	interface Props {
		checked?: boolean;
		label?: string;
		disabled?: boolean;
		onchange?: (val: boolean) => void;
	}

	let { checked = $bindable(false), label = '', disabled = false, onchange }: Props = $props();

	function toggle() {
		if (disabled) return;
		checked = !checked;
		onchange?.(checked);
	}
</script>

<label class={cn('inline-flex items-center gap-2 select-none', disabled ? 'opacity-50' : 'cursor-pointer')}>
	<button
		type="button"
		role="switch"
		aria-checked={checked}
		{disabled}
		onclick={toggle}
		class={cn(
			'relative inline-flex h-5 w-9 shrink-0 rounded-full border border-transparent transition-colors',
			checked ? 'bg-primary' : 'bg-surface-alt border-border'
		)}
	>
		<span
			class={cn(
				'pointer-events-none block h-4 w-4 rounded-full bg-white shadow transition-transform mt-[1px]',
				checked ? 'translate-x-4' : 'translate-x-0.5'
			)}
		></span>
	</button>
	{#if label}
		<span class="text-xs text-foreground">{label}</span>
	{/if}
</label>
