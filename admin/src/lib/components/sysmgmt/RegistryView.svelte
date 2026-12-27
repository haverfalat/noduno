<script lang="ts">
	import { untrack } from 'svelte';
	import { RefreshCw, Folder, FolderPlus, Plus, Trash2, ArrowUp, ChevronRight, ChevronDown } from 'lucide-svelte';
	import { sysMgmtCall } from '$api/session';
	import { confirmDialog } from '$stores/dialog.svelte';
	import Button from '$components/ui/Button.svelte';
	import Input from '$components/ui/Input.svelte';
	import Select from '$components/ui/Select.svelte';

	interface RegKey {
		path: string;
		subkeys?: string[];
		values?: { name: string; type: string; data: string }[];
	}

	interface Props {
		deviceId: number;
		deviceOS?: string;
	}

	let { deviceId, deviceOS = '' }: Props = $props();
	let path = $state('');
	let draft = $state('');
	let keyData = $state<RegKey | null>(null);
	let loading = $state(false);
	let status = $state('');
	let statusOk = $state(false);
	let branches = $state<Record<string, string[]>>({});
	let expanded = $state<Record<string, boolean>>({});
	let sequence = 0;

	let newValName = $state('');
	let newValType = $state('REG_SZ');
	let newValData = $state('');
	let newSubkeyName = $state('');

	const osLower = $derived(deviceOS.toLowerCase());
	const isWindows = $derived(osLower === 'windows' || /^HKEY_|^HK(LM|CU|CR|U|CC)/i.test(path));
	const isMacDefaults = $derived(path === 'defaults' || path.startsWith('defaults/'));
	const isSysctl = $derived(path === 'sysctl' || path.startsWith('sysctl/') || (!isWindows && !isMacDefaults && (osLower === 'linux' || osLower === 'darwin')));

	const valueTypeOptions = $derived.by(() => {
		if (isWindows) {
			return [
				{ value: 'REG_SZ', label: 'REG_SZ (String)' },
				{ value: 'REG_EXPAND_SZ', label: 'REG_EXPAND_SZ (Expandable)' },
				{ value: 'REG_DWORD', label: 'REG_DWORD (32-bit int)' },
				{ value: 'REG_QWORD', label: 'REG_QWORD (64-bit int)' },
				{ value: 'REG_MULTI_SZ', label: 'REG_MULTI_SZ (Multi-line)' },
				{ value: 'REG_BINARY', label: 'REG_BINARY (Hex bytes)' }
			];
		}
		if (isMacDefaults) {
			return [
				{ value: 'PLIST_STRING', label: 'PLIST_STRING' },
				{ value: 'PLIST_INT', label: 'PLIST_INT' },
				{ value: 'PLIST_FLOAT', label: 'PLIST_FLOAT' },
				{ value: 'PLIST_BOOL', label: 'PLIST_BOOL (true/false)' },
				{ value: 'PLIST_DATA', label: 'PLIST_DATA (Hex)' }
			];
		}
		return [
			{ value: 'SYSCTL_STR', label: 'SYSCTL_STR' },
			{ value: 'SYSCTL_INT', label: 'SYSCTL_INT' }
		];
	});

	$effect(() => {
		const valid = valueTypeOptions.some((o) => o.value === newValType);
		if (!valid && valueTypeOptions.length > 0) {
			newValType = valueTypeOptions[0].value;
		}
	});

	const dataPlaceholder = $derived.by(() => {
		switch (newValType) {
			case 'REG_DWORD':
			case 'REG_QWORD':
			case 'PLIST_INT':
			case 'SYSCTL_INT':
				return 'Decimal or 0x hex (e.g. 1 or 0x2a)';
			case 'REG_BINARY':
			case 'PLIST_DATA':
				return 'Hex bytes (e.g. 0a 1b 2c ff)';
			case 'REG_MULTI_SZ':
				return 'One string per line (use \\n)';
			case 'PLIST_BOOL':
				return 'true or false';
			case 'PLIST_FLOAT':
				return 'Float (e.g. 1.5)';
			default:
				return 'Value data';
		}
	});

	const canWriteValues = $derived(isWindows ? path !== '' : isMacDefaults ? path.includes('/') : isSysctl && path !== '');
	const canDeleteValues = $derived(isWindows || (isMacDefaults && path.includes('/')));

	function child(parent: string, name: string) {
		if (!parent) return name;
		const sep = parent.startsWith('sysctl') || parent.startsWith('defaults') ? '/' : '\\';
		return parent + sep + name;
	}

	function parentOf(target: string) {
		return target.replace(/[\\/]?[^\\/]+$/, '');
	}

	async function load(target = draft) {
		const serial = ++sequence;
		loading = true;
		status = '';
		statusOk = false;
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
			if (serial === sequence) {
				statusOk = false;
				status = err instanceof Error ? err.message : String(err);
			}
		} finally {
			if (serial === sequence) loading = false;
		}
	}

	function selectRow(v: { name: string; type: string; data: string }) {
		newValName = v.name || '(Default)';
		if (valueTypeOptions.some((o) => o.value === v.type)) {
			newValType = v.type;
		}
		newValData = v.data;
	}

	async function setValue() {
		if (!newValName.trim() && !isWindows) return;
		status = '';
		statusOk = false;
		try {
			const dataToSend = newValType === 'REG_MULTI_SZ' ? newValData.replace(/\\n/g, '\n') : newValData;
			await sysMgmtCall(deviceId, {
				op: 'reg.set',
				path,
				name: newValName.trim(),
				value_type: newValType,
				value_data: dataToSend
			});
			statusOk = true;
			status = `Saved ${newValName.trim() || '(Default)'} (${newValType})`;
			await load(path);
		} catch (err) {
			statusOk = false;
			status = err instanceof Error ? err.message : String(err);
		}
	}

	async function createSubkey() {
		const sub = newSubkeyName.trim();
		if (!sub || !path) return;
		status = '';
		statusOk = false;
		try {
			await sysMgmtCall(deviceId, { op: 'reg.mkdir', path: child(path, sub) });
			newSubkeyName = '';
			statusOk = true;
			status = `Created subkey ${sub}`;
			await load(path);
		} catch (err) {
			statusOk = false;
			status = err instanceof Error ? err.message : String(err);
		}
	}

	async function deleteValue(name: string) {
		if (!(await confirmDialog(`Delete value "${name || '(Default)'}"?`))) return;
		status = '';
		statusOk = false;
		try {
			await sysMgmtCall(deviceId, { op: 'reg.delete', path, name: name || '(Default)' });
			await load(path);
		} catch (err) {
			statusOk = false;
			status = err instanceof Error ? err.message : String(err);
		}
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
		<Button type="button" size="sm" variant="outline" disabled={!path || loading} onclick={() => load(parentOf(path))}>
			<ArrowUp class="h-3.5 w-3.5" /> Up
		</Button>
		<Input
			bind:value={draft}
			placeholder={isWindows ? 'HKEY_LOCAL_MACHINE\\SOFTWARE\\...' : osLower === 'darwin' ? 'defaults/NSGlobalDomain or sysctl/kern' : 'sysctl/net/ipv4'}
			class="font-mono text-xs flex-1"
		/>
		<Button type="submit" variant="default" size="sm" disabled={loading}>
			<RefreshCw class={`h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`} /> Browse
		</Button>
	</form>

	{#if status}
		<div class={`text-xs ${statusOk ? 'text-success' : 'text-destructive'}`}>{status}</div>
	{/if}

	<div class="grid grid-cols-1 lg:grid-cols-[280px_1fr] gap-3">
		<div class="rounded-md border border-border bg-surface p-2 space-y-1 max-h-[64vh] overflow-y-auto">
			{#snippet tree(parent: string)}
				<ul class="pl-2.5 border-l border-border/70 space-y-0.5">
					{#each branches[parent] ?? [] as name}
						{@const id = child(parent, name)}
						<li>
							<div class="flex items-center gap-0.5 min-w-0">
								<button
									type="button"
									class="h-6 w-5 shrink-0 inline-flex items-center justify-center rounded text-muted-foreground hover:text-foreground hover:bg-surface-alt"
									aria-label={`Toggle ${name}`}
									aria-expanded={!!expanded[id]}
									onclick={() => {
										if (expanded[id]) expanded[id] = false;
										else void load(id);
									}}
								>
									{#if expanded[id]}
										<ChevronDown class="h-3.5 w-3.5" />
									{:else}
										<ChevronRight class="h-3.5 w-3.5" />
									{/if}
								</button>
								<button
									type="button"
									class={`flex-1 min-w-0 flex items-center gap-1.5 px-1.5 py-1 rounded text-xs text-left truncate ${path === id ? 'bg-surface-alt font-semibold text-foreground' : 'text-foreground/90 hover:bg-surface-alt/60'}`}
									onclick={() => load(id)}
								>
									<Folder class="h-3.5 w-3.5 shrink-0 text-muted-foreground" />
									<span class="truncate">{name}</span>
								</button>
							</div>
							{#if expanded[id]}{@render tree(id)}{/if}
						</li>
					{/each}
				</ul>
			{/snippet}

			<button
				type="button"
				class="w-full text-left px-2 py-1 rounded text-xs font-semibold hover:bg-surface-alt"
				onclick={() => load('')}
			>
				{isWindows ? 'Windows Registry' : osLower === 'darwin' ? 'macOS Config (defaults / sysctl)' : 'Linux Config (sysctl)'}
			</button>
			{@render tree('')}

			{#if isWindows && path}
				<div class="pt-2 mt-2 border-t border-border flex items-center gap-1.5">
					<Input bind:value={newSubkeyName} placeholder="New subkey..." class="font-mono text-xs flex-1" />
					<Button size="sm" variant="secondary" onclick={createSubkey} disabled={!newSubkeyName.trim()} title="Create Subkey">
						<FolderPlus class="h-3.5 w-3.5" />
					</Button>
				</div>
			{/if}
		</div>

		<div class="rounded-md border border-border bg-surface overflow-hidden flex flex-col">
			{#if canWriteValues}
				<div class="p-2 border-b border-border flex flex-wrap items-center gap-2">
					<Input bind:value={newValName} placeholder={isWindows ? 'Value name (blank = Default)' : 'Key / parameter name'} class="w-44 font-mono text-xs" />
					<Select bind:value={newValType} class="w-44 text-xs">
						{#each valueTypeOptions as opt}
							<option value={opt.value}>{opt.label}</option>
						{/each}
					</Select>
					<Input bind:value={newValData} placeholder={dataPlaceholder} class="flex-1 min-w-[160px] font-mono text-xs" />
					<Button size="sm" variant="secondary" onclick={setValue} disabled={!newValName.trim() && !isWindows}>
						<Plus class="h-3.5 w-3.5" /> Set
					</Button>
				</div>
			{/if}
			<div class="overflow-x-auto flex-1">
				<table class="w-full text-xs">
					<thead class="bg-surface-alt text-muted-foreground border-b border-border">
						<tr>
							<th class="text-left px-3 py-2">Name</th>
							<th class="text-left px-3 py-2">Type</th>
							<th class="text-left px-3 py-2">Data</th>
							{#if canDeleteValues}<th class="text-right px-3 py-2">Del</th>{/if}
						</tr>
					</thead>
					<tbody class="divide-y divide-border/50">
						{#each keyData?.values ?? [] as v}
							<tr class="hover:bg-surface-alt/40 cursor-pointer" onclick={() => selectRow(v)}>
								<td class="px-3 py-1.5 font-mono">{v.name || '(Default)'}</td>
								<td class="px-3 py-1.5 text-muted-foreground font-mono whitespace-nowrap">{v.type}</td>
								<td class="px-3 py-1.5 font-mono break-all whitespace-pre-wrap">{v.data}</td>
								{#if canDeleteValues}
									<td class="px-3 py-1.5 text-right" onclick={(e) => e.stopPropagation()}>
										<Button size="sm" variant="ghost" class="text-destructive" onclick={() => deleteValue(v.name)}>
											<Trash2 class="h-3 w-3" />
										</Button>
									</td>
								{/if}
							</tr>
						{:else}
							<tr>
								<td colspan={canDeleteValues ? 4 : 3} class="px-3 py-8 text-center text-muted-foreground">
									No values in this key
								</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		</div>
	</div>
</div>
