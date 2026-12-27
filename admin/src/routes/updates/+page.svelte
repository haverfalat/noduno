<script lang="ts">
	import { RefreshCw, CloudDownload } from 'lucide-svelte';
	import { bgTasks } from '$stores/bgTasks.svelte';
	import { opsApi } from '$api/endpoints';
	import type { ReleaseInfo } from '$api/types';
	import Button from '$components/ui/Button.svelte';
	import Badge from '$components/ui/Badge.svelte';
	import { formatBytes, formatOS } from '$utils/format';

	let releases = $state<ReleaseInfo[]>([]);
	let syncing = $state(false);

	async function load() {
		releases = (await opsApi.releases()) ?? [];
		if (typeof window !== 'undefined') {
			window.dispatchEvent(new CustomEvent('noduno:check-update'));
		}
	}

	async function syncGitHub() {
		syncing = true;
		const task = bgTasks.begin({ kind: 'task', label: 'Syncing releases' });
		try {
			await opsApi.syncReleases();
			await load();
		} finally {
			task.finish();
			syncing = false;
		}
	}

	$effect(() => {
		load();
	});
</script>

<div class="flex flex-col h-full">
	<div class="page-toolbar shrink-0 md:h-11 border-b border-border bg-surface px-4 flex items-center justify-between gap-2">
		<h1 class="text-sm font-semibold">Updates & Releases</h1>
		<div class="flex items-center gap-2">
			<Button size="sm" variant="default" onclick={syncGitHub} disabled={syncing}>
				<CloudDownload class="h-3.5 w-3.5" /> {syncing ? 'Syncing...' : 'Sync from GitHub'}
			</Button>
			<Button size="sm" variant="ghost" onclick={load}><RefreshCw class="h-3.5 w-3.5" /></Button>
		</div>
	</div>
	<div class="flex-1 overflow-y-auto p-4">
		<div class="rounded-md border border-border bg-surface overflow-hidden">
			<table class="w-full text-xs">
				<thead class="bg-surface-alt text-muted-foreground border-b border-border">
					<tr>
						<th class="text-left px-3 py-2 font-medium">Kind</th>
						<th class="text-left px-3 py-2 font-medium">Platform</th>
						<th class="text-left px-3 py-2 font-medium">Version</th>
						<th class="text-left px-3 py-2 font-medium">Size</th>
						<th class="text-left px-3 py-2 font-medium">Updated</th>
					</tr>
				</thead>
				<tbody class="divide-y divide-border/50">
					{#each releases as r}
						<tr class="hover:bg-surface-alt/40">
							<td class="px-3 py-2"><Badge>{r.kind || 'agent'}</Badge></td>
							<td class="px-3 py-2 font-medium">{formatOS(r.os)} {r.arch}</td>
							<td class="px-3 py-2">{r.version}</td>
							<td class="px-3 py-2 text-muted-foreground">{formatBytes(r.size)}</td>
							<td class="px-3 py-2 text-muted-foreground">{r.updated}</td>
						</tr>
					{:else}
						<tr><td colspan="5" class="px-3 py-8 text-center text-muted-foreground">No releases cached on server.</td></tr>
					{/each}
				</tbody>
			</table>
		</div>
	</div>
</div>
