<script lang="ts">
	import { Upload, Download, Archive, X, HardDriveDownload } from 'lucide-svelte';
	import type { TransferPhase } from '$api/files';
	import { formatBytes, formatSpeed, formatEta } from '$utils/format';

	export interface ActiveTransfer {
		id: string;
		direction: 'upload' | 'download' | 'archive';
		label: string;
		phase: TransferPhase;
		loaded: number;
		total: number;
		speedBps: number;
		etaSeconds: number;
		currentFile?: string;
		fileIndex?: number;
		fileCount?: number;
		cancelling?: boolean;
		cancel: () => void;
	}

	interface Props {
		transfers: ActiveTransfer[];
	}

	let { transfers }: Props = $props();

	function phaseLabel(t: ActiveTransfer): string {
		if (t.cancelling) return 'Cancelling...';
		if (t.phase === 'archiving') return 'Archiving';
		if (t.phase === 'saving') return 'Saving';
		return t.direction === 'upload' ? 'Uploading' : 'Downloading';
	}

	function pctOf(t: ActiveTransfer): number | null {
		return t.total > 0 ? Math.min(100, Math.round((t.loaded / t.total) * 100)) : null;
	}

	function etaOf(t: ActiveTransfer): string {
		return t.etaSeconds > 0 ? formatEta(t.etaSeconds) : '';
	}
</script>

{#if transfers.length > 0}
	<div class="shrink-0 border-b border-border bg-surface-alt/60 divide-y divide-border/60">
		{#each transfers as t (t.id)}
			<div class="px-3 py-2 space-y-1.5 text-xs tabular-nums">
				<div class="flex items-center justify-between gap-2">
					<div class="flex items-center gap-2 min-w-0">
						{#if t.phase === 'archiving' || t.direction === 'archive'}
							<Archive class="h-3.5 w-3.5 text-primary shrink-0" />
						{:else if t.phase === 'saving'}
							<HardDriveDownload class="h-3.5 w-3.5 text-primary shrink-0" />
						{:else if t.direction === 'upload'}
							<Upload class="h-3.5 w-3.5 text-primary shrink-0" />
						{:else}
							<Download class="h-3.5 w-3.5 text-primary shrink-0" />
						{/if}
						<span class="shrink-0 rounded bg-primary/15 px-1.5 py-0.5 text-[10px] font-semibold uppercase tracking-wide text-primary">
							{phaseLabel(t)}
						</span>
						<span class="truncate font-medium text-foreground">{t.label}</span>
						{#if t.fileCount && t.fileCount > 1}
							<span class="shrink-0 text-muted-foreground">({t.fileIndex ?? 1}/{t.fileCount} files)</span>
						{/if}
					</div>
					<div class="flex items-center gap-2.5 shrink-0">
						<span class="text-muted-foreground">
							{#if t.total > 0}
								{formatBytes(t.loaded)} / {formatBytes(t.total)} ({pctOf(t)}%)
							{:else if t.loaded > 0}
								{formatBytes(t.loaded)}
							{:else}
								Preparing...
							{/if}
						</span>
						{#if t.speedBps > 0 && t.phase !== 'saving'}
							<span class="font-medium text-foreground">{formatSpeed(t.speedBps)}</span>
						{/if}
						{#if etaOf(t) && t.phase !== 'saving'}
							<span class="text-muted-foreground">ETA {etaOf(t)}</span>
						{/if}
						<button
							type="button"
							onclick={t.cancel}
							disabled={t.cancelling}
							title="Cancel transfer"
							class="inline-flex items-center gap-1 rounded border border-border bg-background px-1.5 py-0.5 text-[11px] font-medium text-muted-foreground hover:border-destructive/60 hover:text-destructive disabled:opacity-50 transition-colors"
						>
							<X class="h-3 w-3" />
							<span>Cancel</span>
						</button>
					</div>
				</div>

				{#if t.currentFile}
					<div class="truncate text-[11px] font-mono text-muted-foreground">
						{t.currentFile}
					</div>
				{/if}

				<div class="h-1.5 w-full rounded-sm bg-background overflow-hidden">
					{#if pctOf(t) !== null && t.phase !== 'saving'}
						<div
							class="h-full bg-primary transition-[width] duration-150"
							style={`width: ${pctOf(t)}%`}
						></div>
					{:else}
						<div class="h-full w-1/3 bg-primary/80 animate-pulse"></div>
					{/if}
				</div>
			</div>
		{/each}
	</div>
{/if}
