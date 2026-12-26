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
		aria-label={label || 'Toggle'}
		{disabled}
		onclick={toggle}
		class={cn(
			'relative inline-flex h-5 w-9 shrink-0 items-center rounded-full border p-0 box-border transition-colors duration-100',
			checked ? 'bg-primary border-primary' : 'bg-surface-alt border-border'
		)}
	>
		<span
			class={cn(
				'pointer-events-none block h-[14px] w-[14px] rounded-full bg-white shadow-sm transition-[left] duration-100 absolute top-1/2 -translate-y-1/2',
				checked ? 'left-[calc(100%-16px)]' : 'left-[2px]'
			)}
		></span>
	</button>
	{#if label}
		<span class="text-xs text-foreground leading-none">{label}</span>
	{/if}
</label>
