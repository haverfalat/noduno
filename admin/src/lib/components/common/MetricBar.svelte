<script lang="ts">
	import { meterClass } from '$utils/format';

	interface Props {
		label: string;
		value: number;
		detail?: string;
	}

	let { label, value, detail = '' }: Props = $props();
	const pct = $derived(Math.max(0, Math.min(100, value || 0)));
</script>

<div class="space-y-1 tabular-nums">
	<div class="flex items-center justify-between text-xs">
		<span class="text-muted-foreground">{label}</span>
		<span class="font-medium text-foreground">{detail || `${pct.toFixed(0)}%`}</span>
	</div>
	<div class="h-1.5 w-full rounded-sm bg-surface-alt overflow-hidden">
		<div class={`h-full rounded-sm transition-[width] duration-150 ${meterClass(pct)}`} style={`width:${pct}%`}></div>
	</div>
</div>
