<script lang="ts">
	import { untrack } from 'svelte';
	import { RefreshCw, Folder, Plus, Trash2, ArrowUp } from 'lucide-svelte';
	import { sysMgmtCall } from '$api/session';
	import { confirmDialog } from '$stores/dialog.svelte';
	import Button from '$components/ui/Button.svelte';
	import Input from '$components/ui/Input.svelte';

	interface RegKey {
		path: string;
		subkeys?: string[];
		values?: { name: string; type: string; data: string }[];
	}

	interface Props {
		deviceId: number;
	}

	let { deviceId }: Props = $props();
	let path = $state('');
	let draft = $state('');
	let keyData = $state<RegKey | null>(null);
	let loading = $state(false);
	let status = $state('');
	let branches = $state<Record<string, string[]>>({});
	let expanded = $state<Record<string, boolean>>({});
	let sequence = 0;

	function child(parent: string, name: string) {
		if (!parent) return name;
		return parent + (parent.startsWith('sysctl') ? '/' : '\\') + name;
	}

	function parentOf(target: string) {
		return target.replace(/[\\/]?[^\\/]+$/, '');
	}

	async function load(target = draft) {
		const serial = ++sequence;
		loading = true;
		status = '';
		try {
			const resp = await sysMgmtCall<{ registry?: RegKey }>(deviceId, { op: 'reg.list', path: target });
			if (serial !== sequence) return;
			if (!resp.registry) throw new Error('Missing registry response');
			keyData = resp.registry;
			path = keyData.path;
			draft = path;
			branches[path] = keyData.subkeys ?? [];
			expanded[path] = true;
			let branch = path.replace(/[\\/]+$/, '');
			while (branch) {
				const parent = parentOf(branch);
				const name = branch.slice(parent.length).replace(/^[\\/]/, '');
				if (!branches[parent]?.includes(name)) branches[parent] = [...(branches[parent] ?? []), name];
				expanded[parent] = true;
				branch = parent;
			}
		} catch (err) {
			if (serial === sequence) status = err instanceof Error ? err.message : String(err);
		} finally {
			if (serial === sequence) loading = false;
		}
	}

	let newValName = $state('');
	let newValData = $state('');

	async function setValue() {
		if (!newValName.trim()) return;
		await sysMgmtCall(deviceId, { op: 'reg.set', path, name: newValName.trim(), value: newValData, value_type: 'REG_SZ' });
		newValName = '';
		newValData = '';
		await load(path);
	}

	async function deleteValue(name: string) {
		if (!(await confirmDialog(`Delete value "${name}"?`))) return;
		await sysMgmtCall(deviceId, { op: 'reg.delete', path, name });
		await load(path);
	}

	$effect(() => {
		if (deviceId) untrack(() => { branches = {}; expanded = {}; void load(''); });
		return () => { sequence++; };
	});
</script>

<div class="space-y-3">
	<form
		onsubmit={(e) => {
			e.preventDefault();
			load(draft);
		}}
		class="flex items-center gap-2"
	>
		<Button type="button" size="sm" variant="outline" disabled={!path || loading} onclick={() => load(parentOf(path))}><ArrowUp size={16} /> Up</Button>
		<Input bind:value={draft} placeholder="Registry key or config path..." class="font-mono text-xs flex-1" />
		<Button type="submit" variant="default" disabled={loading}>
			<RefreshCw class={`h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`} /> Browse
		</Button>
	</form>
	{#if status}<div class="text-xs text-destructive">{status}</div>{/if}

	<div class="grid grid-cols-1 lg:grid-cols-[280px_1fr] gap-3">
		<div class="rounded-md border border-border bg-surface p-2 space-y-1 max-h-[62vh] overflow-y-auto">
			{#snippet tree(parent: string)}
				<ul class="pl-2 border-l border-border">
					{#each branches[parent] ?? [] as name}
						{@const id = child(parent, name)}
						<li>
							<div class="flex items-center">
								<button type="button" class="w-7 shrink-0" aria-label={`Toggle ${name}`} aria-expanded={!!expanded[id]} onclick={() => { if (expanded[id]) expanded[id] = false; else void load(id); }}>{expanded[id] ? '?' : '?'}</button>
								<button type="button" class={`flex items-center gap-1 px-1 py-1 text-xs ${path === id ? 'bg-surface-alt font-semibold' : ''}`} onclick={() => load(id)}><Folder size={14} />{name}</button>
							</div>
							{#if expanded[id]}{@render tree(id)}{/if}
						</li>
					{/each}
				</ul>
			{/snippet}
			<button class="px-2 py-1 text-xs font-semibold" onclick={() => load('')}>Registry / Config</button>
			{@render tree('')}
		</div>

		<div class="rounded-md border border-border bg-surface overflow-hidden">
			<div class="p-2 border-b border-border flex items-center gap-2">
				<Input bind:value={newValName} placeholder="Value name" class="w-40 font-mono text-xs" />
				<Input bind:value={newValData} placeholder="Value data" class="flex-1 font-mono text-xs" />
				<Button size="sm" variant="secondary" onclick={setValue} disabled={!newValName.trim()}><Plus class="h-3.5 w-3.5" /> Set</Button>
			</div>
			<table class="w-full text-xs">
				<thead class="bg-surface-alt text-muted-foreground border-b border-border">
					<tr><th class="text-left px-3 py-2">Name</th><th class="text-left px-3 py-2">Type</th><th class="text-left px-3 py-2">Data</th><th class="text-right px-3 py-2">Del</th></tr>
				</thead>
				<tbody class="divide-y divide-border/50">
					{#each keyData?.values ?? [] as v}
						<tr>
							<td class="px-3 py-1.5 font-mono">{v.name || '(Default)'}</td>
							<td class="px-3 py-1.5 text-muted-foreground">{v.type}</td>
							<td class="px-3 py-1.5 font-mono break-all">{v.data}</td>
							<td class="px-3 py-1.5 text-right">
								<Button size="sm" variant="ghost" class="text-destructive" onclick={() => deleteValue(v.name)}>
									<Trash2 class="h-3 w-3" />
								</Button>
							</td>
						</tr>
					{:else}
						<tr><td colspan="4" class="px-3 py-8 text-center text-muted-foreground">No values</td></tr>
					{/each}
				</tbody>
			</table>
		</div>
	</div>
</div>
