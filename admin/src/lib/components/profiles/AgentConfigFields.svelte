<script lang="ts">
	import type { AgentConfigForm } from './agentConfig';
	import Input from '$components/ui/Input.svelte';
	import Switch from '$components/ui/Switch.svelte';

	interface Props {
		value: AgentConfigForm;
		title?: string;
		compact?: boolean;
	}

	let { value = $bindable(), title = '', compact = false }: Props = $props();
</script>

<div class="space-y-3 text-xs">
	<div class="grid grid-cols-2 gap-3">
		<label class="block space-y-1">
			<span class="text-muted-foreground">Heartbeat (sec)</span>
			<Input type="number" bind:value={value.heartbeat_sec} min={2} max={120} />
		</label>
		<label class="block space-y-1">
			<span class="text-muted-foreground">Monitoring (sec)</span>
			<Input type="number" bind:value={value.monitor_sec} min={5} max={300} />
		</label>
	</div>

	<div class={`${compact ? 'space-y-3' : 'rounded-md border border-border bg-background/50 p-3 space-y-3'}`}>
		{#if title}
			<div class="text-xs font-semibold text-foreground">{title}</div>
		{/if}

		<div class="flex items-center justify-between gap-3">
			<Switch bind:checked={value.apps_log_enabled} label="Application Activity Log" />
			<div class="flex items-center gap-1.5 shrink-0">
				<span class="text-[11px] text-muted-foreground">Min usage (s)</span>
				<Input type="number" bind:value={value.apps_min_usage_sec} min={0} max={3600} class="w-20" />
			</div>
		</div>

		<div class="space-y-2 border-t border-border/60 pt-2.5">
			<Switch bind:checked={value.disk_log_enabled} label="Disk Activity Log (created, moved, renamed, deleted)" />
			{#if value.disk_log_enabled}
				<div class="pl-1 space-y-1.5">
					<Switch bind:checked={value.disk_watch_other_drives} label="Watch other drives (secondary/mounted volumes)" />
					<Switch bind:checked={value.disk_watch_all_files} label="Watch everything including system files" />
				</div>
			{/if}
		</div>

		<div class="space-y-2 border-t border-border/60 pt-2.5">
			<div class="flex items-center justify-between gap-3">
				<Switch bind:checked={value.screenshots_enabled} label="Screenshot History Log" />
				<div class="flex items-center gap-1.5 shrink-0">
					<span class="text-[11px] text-muted-foreground">Interval (s)</span>
					<Input type="number" bind:value={value.screenshot_interval_sec} min={10} max={3600} class="w-20" />
				</div>
			</div>
			{#if value.screenshots_enabled}
				<Switch bind:checked={value.screenshot_skip_idle} label="Discard screenshots when user is idle" />
			{/if}
		</div>
	</div>
</div>
