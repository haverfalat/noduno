<script lang="ts">
	import { formatDuration } from '$utils/format';
	import { buildSessions, clipSessions, totalSeconds, type ConnEvent } from '$utils/connections';
	import Select from '$components/ui/Select.svelte';

	interface Props {
		events: ConnEvent[];
		online: boolean;
		lastSeen: string;
	}

	let { events, online, lastSeen }: Props = $props();
	let days = $state(7);

	const DAY = 86_400_000;
	const sessions = $derived(buildSessions(events, online, lastSeen));
	const rows = $derived.by(() => {
		const today = new Date();
		today.setHours(0, 0, 0, 0);
		const out: { label: string; start: number; parts: { start: number; end: number }[]; secs: number }[] = [];
		for (let i = 0; i < Number(days); i++) {
			const d = new Date(today);
			d.setDate(d.getDate() - i);
			const start = d.getTime();
			const parts = clipSessions(sessions, start, start + DAY);
			out.push({
				label: d.toLocaleDateString(undefined, { month: 'short', day: 'numeric', weekday: 'short' }),
				start,
				parts,
				secs: totalSeconds(parts)
			});
		}
		return out;
	});
	const windowStart = $derived(rows.length ? rows[rows.length - 1].start : Date.now());
	const windowParts = $derived(clipSessions(sessions, windowStart, Date.now()));
	const connectedSecs = $derived(totalSeconds(windowParts));
	const windowSecs = $derived(Math.max(1, Math.round((Date.now() - windowStart) / 1000)));
	const longest = $derived(Math.max(0, ...sessions.map((s) => Math.round((s.end - s.start) / 1000))));
	const current = $derived(sessions.find((s) => s.ongoing));

	function pct(ms: number, base: number) {
		return `${(((ms - base) / DAY) * 100).toFixed(3)}%`;
	}

	function hm(ms: number) {
		return new Date(ms).toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' });
	}
</script>

<div class="rounded-md border border-border bg-surface">
	<div class="flex flex-wrap items-center justify-between gap-2 px-3 py-2 border-b border-border">
		<div class="text-xs font-semibold">Connection Timeline</div>
		<div class="flex flex-wrap items-center gap-4 text-xs text-muted-foreground tabular-nums">
			<span>
				{online ? 'Connected' : 'Offline'}{current ? ` for ${formatDuration(Math.round((current.end - current.start) / 1000))}` : ''}
			</span>
			<span>Uptime {Math.min(100, (connectedSecs / windowSecs) * 100).toFixed(1)}%</span>
			<span>{sessions.length} sessions</span>
			<span>Longest {formatDuration(longest)}</span>
			<Select bind:value={days} class="h-7 text-xs w-28">
				<option value={3}>Last 3 days</option>
				<option value={7}>Last 7 days</option>
				<option value={14}>Last 14 days</option>
				<option value={30}>Last 30 days</option>
			</Select>
		</div>
	</div>

	<div class="p-3 space-y-1">
		<div class="flex items-center gap-3 text-[10px] text-muted-foreground tabular-nums">
			<span class="w-24 shrink-0"></span>
			<div class="relative flex-1 h-3">
				{#each [0, 6, 12, 18, 24] as h}
					<span class="absolute -translate-x-1/2" style={`left:${(h / 24) * 100}%`}>{String(h).padStart(2, '0')}:00</span>
				{/each}
			</div>
			<span class="w-16 shrink-0 text-right">Total</span>
		</div>
		{#each rows as row (row.start)}
			<div class="flex items-center gap-3">
				<span class="w-24 shrink-0 text-xs text-muted-foreground">{row.label}</span>
				<div class="relative flex-1 h-5 rounded-[3px] bg-surface-alt overflow-hidden">
					{#each [6, 12, 18] as h}
						<div class="absolute top-0 bottom-0 w-px bg-border/70" style={`left:${(h / 24) * 100}%`}></div>
					{/each}
					{#each row.parts as p}
						<div
							class="absolute top-0 bottom-0 bg-success"
							style={`left:${pct(p.start, row.start)};width:${(((p.end - p.start) / DAY) * 100).toFixed(3)}%;min-width:2px`}
							title={`Connected ${hm(p.start)} to ${hm(p.end)} (${formatDuration(Math.round((p.end - p.start) / 1000))})`}
						></div>
					{/each}
				</div>
				<span class="w-16 shrink-0 text-right text-xs tabular-nums text-muted-foreground">{row.secs ? formatDuration(row.secs) : '-'}</span>
			</div>
		{/each}
	</div>
</div>
