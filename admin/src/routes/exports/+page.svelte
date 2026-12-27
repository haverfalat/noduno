<script lang="ts">
	import { Download, Eye } from 'lucide-svelte';
	import { api, apiUrl } from '$api/client';
	import { bgTasks } from '$stores/bgTasks.svelte';
	import { auth } from '$stores/auth.svelte';
	import { saveWithDialog } from '$utils/save';
	import Button from '$components/ui/Button.svelte';
	import Input from '$components/ui/Input.svelte';
	import Select from '$components/ui/Select.svelte';

	let source = $state('devices');
	let format = $state('csv');
	let query = $state('');
	let limit = $state(1000);
	let busy = $state(false);
	let status = $state('');

	let previewHeaders = $state<string[]>([]);
	let previewRows = $state<string[][]>([]);
	let previewCount = $state<number | null>(null);

	async function runPreview() {
		busy = true;
		status = '';
		try {
			const res = await api.post<{ headers: string[]; rows: string[][]; count: number }>('/export', {
				source,
				format,
				query: query.trim(),
				limit: Number(limit) || 25,
				preview: true
			});
			previewHeaders = res.headers ?? [];
			previewRows = res.rows ?? [];
			previewCount = res.count ?? previewRows.length;
			status = `Previewing ${previewRows.length} row(s).`;
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		} finally {
			busy = false;
		}
	}

	async function runExport() {
		busy = true;
		status = 'Generating export...';
		const controller = new AbortController();
		const task = bgTasks.begin({ kind: 'task', label: 'Exporting ' + source, onStop: () => controller.abort() });
		try {
			const res = await fetch(apiUrl('/export'), {
				method: 'POST',
				signal: controller.signal,
				headers: {
					Authorization: `Bearer ${auth.token}`,
					'Content-Type': 'application/json'
				},
				body: JSON.stringify({
					source,
					format,
					query: query.trim(),
					limit: Number(limit) || 1000,
					preview: false
				})
			});
			if (!res.ok) throw new Error(await res.text());
			const blob = await res.blob();
			const filename = `noduno-${source}-${new Date().toISOString().slice(0, 10)}.${format}`;
			task.finish();
			const saved = await saveWithDialog(blob, filename);
			status = saved ?? 'Export cancelled.';
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		} finally {
			task.finish();
			busy = false;
		}
	}
</script>

<div class="flex flex-col h-full">
	<div class="page-toolbar shrink-0 md:h-11 border-b border-border bg-surface px-4 flex items-center justify-between gap-2">
		<h1 class="text-sm font-semibold">Exports</h1>
		{#if status}<span class="text-xs text-muted-foreground">{status}</span>{/if}
	</div>

	<div class="shrink-0 border-b border-border bg-surface/60 px-4 py-2">
		<div class="flex flex-wrap items-center gap-2">
			<Select bind:value={source} class="w-40">
				<option value="devices">Devices Inventory</option>
				<option value="audit">Audit Log</option>
				<option value="accounts">Accounts</option>
				<option value="roles">Roles</option>
				<option value="schedules">Schedules</option>
			</Select>
			<Select bind:value={format} class="w-32">
				<option value="csv">CSV</option>
				<option value="xlsx">Excel (.xlsx)</option>
				<option value="pdf">PDF</option>
				<option value="json">JSON</option>
				<option value="jsonl">JSONL</option>
				<option value="txt">Plain Text</option>
				<option value="zip">ZIP Bundle</option>
			</Select>
			<Input bind:value={query} placeholder="Filter rows (optional)..." class="flex-1 min-w-44" />
			<Input bind:value={limit} type="number" min="1" max="5000" title="Max rows" class="w-24" />
			<Button size="sm" variant="secondary" onclick={runPreview} disabled={busy}>
				<Eye class="h-3.5 w-3.5" /> Preview
			</Button>
			<Button size="sm" variant="default" onclick={runExport} disabled={busy}>
				<Download class="h-3.5 w-3.5" /> {busy ? 'Exporting...' : 'Download'}
			</Button>
		</div>
	</div>

	<div class="flex-1 min-h-0 overflow-auto">
		{#if previewHeaders.length > 0}
			<table class="w-full text-xs border-collapse">
				<thead class="sticky top-0 z-10 bg-surface-alt text-muted-foreground border-b border-border">
					<tr>
						{#each previewHeaders as h}
							<th class="text-left px-3 py-2 font-medium whitespace-nowrap">{h}</th>
						{/each}
					</tr>
				</thead>
				<tbody class="divide-y divide-border/50">
					{#each previewRows as row}
						<tr class="hover:bg-surface-alt/40">
							{#each row as cell}
								<td class="px-3 py-1.5 whitespace-nowrap text-foreground">{cell}</td>
							{/each}
						</tr>
					{:else}
						<tr><td colspan={previewHeaders.length} class="px-3 py-8 text-center text-muted-foreground">No matching rows.</td></tr>
					{/each}
				</tbody>
			</table>
		{:else}
			<div class="px-4 py-12 text-center text-xs text-muted-foreground">
				{previewCount === 0 ? 'No matching rows.' : 'Choose a dataset and click Preview to inspect rows before downloading.'}
			</div>
		{/if}
	</div>
</div>
