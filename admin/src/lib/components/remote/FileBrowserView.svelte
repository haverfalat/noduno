<script lang="ts">
	import { Folder, File } from 'lucide-svelte';
	import { openSession, type RemoteSession } from '$api/session';
	import { downloadRemoteBytes, uploadRemoteBytes, remoteJoin, remoteSep } from '$api/files';
	import { saveWithDialog, saveFolderFromZip } from '$utils/save';
	import { confirmDialog, promptDialog } from '$stores/dialog.svelte';
	import Button from '$components/ui/Button.svelte';
	import Modal from '$components/ui/Modal.svelte';
	import FileToolbar from './FileToolbar.svelte';
	import { formatBytes } from '$utils/format';

	interface FileEntry {
		name: string;
		path: string;
		dir: boolean;
		size: number;
		mode?: string;
		mod_time?: number;
	}

	interface Props {
		deviceId: number;
		initialPath?: string;
	}

	let { deviceId, initialPath = '' }: Props = $props();
	let session: RemoteSession | null = null;
	let currentPath = $state('');
	let search = $state('');
	let entries = $state<FileEntry[]>([]);
	let selectedPaths = $state<string[]>([]);
	let status = $state('Loading...');
	let loading = $state(false);
	let transfer = $state<{ label: string; rx: number; total: number } | null>(null);
	let fileInput = $state<HTMLInputElement | null>(null);
	let folderInput = $state<HTMLInputElement | null>(null);

	let editorOpen = $state(false);
	let editorPath = $state('');
	let editorContent = $state('');
	let editorSaving = $state(false);

	const filteredEntries = $derived.by(() => {
		const q = search.trim().toLowerCase();
		return q ? entries.filter((e) => e.name.toLowerCase().includes(q)) : entries;
	});
	const selectedEntries = $derived(entries.filter((e) => selectedPaths.includes(e.path)));
	const singleSelected = $derived(selectedEntries.length === 1 ? selectedEntries[0] : null);

	async function ensureSession(): Promise<RemoteSession> {
		if (!session) {
			session = await openSession(deviceId, 'files');
			session.onClose(() => (session = null));
		}
		return session;
	}

	async function callFiles(req: Record<string, unknown>): Promise<Record<string, unknown>> {
		const s = await ensureSession();
		return new Promise((resolve, reject) => {
			const timer = setTimeout(() => reject(new Error('File operation timed out')), 25000);
			const off = s.onMessage((msg) => {
				clearTimeout(timer);
				off();
				if (typeof msg.Error === 'string' && msg.Error) reject(new Error(msg.Error));
				else resolve(msg);
			});
			s.send(req);
		});
	}

	async function listDir(path = '') {
		loading = true;
		status = 'Listing...';
		try {
			const s = await ensureSession();
			const collected: FileEntry[] = [];
			await new Promise<void>((resolve, reject) => {
				const timer = setTimeout(() => { off(); reject(new Error('Directory listing timed out')); }, 25000);
				const off = s.onMessage((msg) => {
					if (typeof msg.Error === 'string' && msg.Error) { clearTimeout(timer); off(); reject(new Error(msg.Error)); return; }
					if (Array.isArray(msg.Entries)) collected.push(...(msg.Entries as FileEntry[]));
					if (msg.Done) { clearTimeout(timer); off(); resolve(); }
				});
				s.send({ Op: 'list', Path: path });
			});
			currentPath = path;
			entries = collected
				.filter((e) => e && (e.name || e.path))
				
				.sort((a, b) => (a.dir === b.dir ? a.name.localeCompare(b.name) : a.dir ? -1 : 1));
			selectedPaths = [];
			status = `${entries.length} item(s)`;
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		} finally {
			loading = false;
		}
	}

	async function downloadSelected(asFolder = false) {
		if (selectedEntries.length === 0) return;
		const asZip = asFolder || selectedEntries.length > 1 || selectedEntries[0].dir;
		const folderName = selectedEntries.length === 1 ? selectedEntries[0].name : `noduno-files-${Date.now()}`;
		const filename = asZip ? `${folderName}.zip` : selectedEntries[0].name;
		status = asZip ? `Archiving ${selectedEntries.length} item(s)...` : `Downloading ${filename}...`;
		transfer = { label: asFolder ? `Downloading folder ${folderName}` : `Downloading ${filename}`, rx: 0, total: 0 };
		try {
			const bytes = await downloadRemoteBytes(
				deviceId,
				asZip ? 'download-zip' : 'download',
				selectedEntries.map((e) => e.path),
				(rx, total) => {
					transfer = { label: asFolder ? `Downloading folder ${folderName}` : `Downloading ${filename}`, rx, total };
					status = total > 0
						? `Downloading ${formatBytes(rx)} / ${formatBytes(total)} (${Math.min(100, Math.round((rx / total) * 100))}%)...`
						: `Downloading ${formatBytes(rx)}...`;
				}
			);
			let saved: string | null;
			if (asFolder) {
				saved = await saveFolderFromZip(bytes, folderName);
			} else {
				const copy = new Uint8Array(bytes.byteLength);
				copy.set(bytes);
				saved = await saveWithDialog(new Blob([copy], { type: 'application/octet-stream' }), filename);
			}
			status = saved ? `${saved} (${formatBytes(bytes.length)})` : 'Download cancelled.';
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		} finally {
			transfer = null;
		}
	}

	async function handleFileUpload(e: Event) {
		const input = e.target as HTMLInputElement;
		const files = Array.from(input.files ?? []);
		if (files.length === 0 || !currentPath) return;
		try {
			for (const file of files) {
				const buf = new Uint8Array(await file.arrayBuffer());
				await uploadRemoteBytes(deviceId, remoteJoin(currentPath, file.name), buf, (sent, total) => {
					status = `Uploading ${file.name}: ${formatBytes(sent)} / ${formatBytes(total)}...`;
				});
			}
			status = `Uploaded ${files.length} file(s).`;
			await listDir(currentPath);
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		} finally {
			input.value = '';
		}
	}

	async function handleFolderUpload(e: Event) {
		const input = e.target as HTMLInputElement;
		const files = Array.from(input.files ?? []);
		if (files.length === 0 || !currentPath) return;
		try {
			const sep = remoteSep(currentPath);
			const createdDirs = new Set<string>();
			for (let i = 0; i < files.length; i++) {
				const f = files[i];
				const parts = (f.webkitRelativePath || f.name).replace(/^[\\/]+/, '').split(/[\\/]/);
				if (parts.length > 1) {
					let dir = currentPath;
					for (let j = 0; j < parts.length - 1; j++) {
						dir = remoteJoin(dir, parts[j]);
						if (!createdDirs.has(dir)) {
							await callFiles({ Op: 'mkdir', Path: dir }).catch(() => {});
							createdDirs.add(dir);
						}
					}
				}
				status = `Uploading folder (${i + 1}/${files.length}): ${f.name}...`;
				await uploadRemoteBytes(deviceId, remoteJoin(currentPath, parts.join(sep)), new Uint8Array(await f.arrayBuffer()));
			}
			status = `Uploaded folder (${files.length} file(s)).`;
			await listDir(currentPath);
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		} finally {
			input.value = '';
		}
	}

	async function openEditor(target?: FileEntry) {
		const item = target ?? singleSelected;
		if (!item || item.dir) return;
		if (item.size > 2 * 1024 * 1024) { status = 'File exceeds 2 MB editor limit; use Download instead.'; return; }
		status = `Loading ${item.name}...`;
		try {
			const bytes = await downloadRemoteBytes(deviceId, 'download', [item.path]);
			editorPath = item.path;
			editorContent = new TextDecoder().decode(bytes);
			editorOpen = true;
			status = `${entries.length} item(s)`;
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		}
	}

	async function saveEditor() {
		editorSaving = true;
		try {
			await uploadRemoteBytes(deviceId, editorPath, new TextEncoder().encode(editorContent));
			editorOpen = false;
			status = `Saved ${editorPath}.`;
			await listDir(currentPath);
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		} finally {
			editorSaving = false;
		}
	}

	async function runOp(req: Record<string, unknown>) {
		status = 'Working...';
		try {
			await callFiles(req);
			await listDir(currentPath);
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		}
	}

	function goUp() {
		if (!currentPath) return;
		const norm = currentPath.replace(/[\\/]+$/, '');
		const idx = Math.max(norm.lastIndexOf('/'), norm.lastIndexOf('\\'));
		void listDir(idx <= 0 ? '' : norm.slice(0, idx + 1));
	}

	function toggleRow(path: string, multi: boolean) {
		selectedPaths = multi
			? selectedPaths.includes(path) ? selectedPaths.filter((x) => x !== path) : [...selectedPaths, path]
			: [path];
	}

	$effect(() => {
		if (deviceId) void listDir(initialPath || '');
		return () => { session?.close(); session = null; };
	});
</script>

<input bind:this={fileInput} type="file" multiple class="hidden" onchange={handleFileUpload} />
<input bind:this={folderInput} type="file" webkitdirectory class="hidden" onchange={handleFolderUpload} />

<div class="rounded-md border border-border bg-surface flex flex-col overflow-hidden h-[76vh]">
	<FileToolbar
		bind:currentPath
		bind:search
		{loading}
		selectedCount={selectedPaths.length}
		singleIsFile={!!singleSelected && !singleSelected.dir}
		singleIsDir={!!singleSelected && singleSelected.dir}
		onGoUp={goUp}
		onRoots={() => void listDir('')}
		onNavigate={() => void listDir(currentPath)}
		onRefresh={() => void listDir(currentPath)}
		onUpload={() => fileInput?.click()}
		onUploadFolder={() => folderInput?.click()}
		onDownload={() => void downloadSelected(false)}
		onDownloadFolder={() => void downloadSelected(true)}
		onNewFile={async () => {
			const name = await promptDialog('New filename:', '', 'New File');
			if (name?.trim() && currentPath) { editorPath = remoteJoin(currentPath, name.trim()); editorContent = ''; editorOpen = true; }
		}}
		onMkdir={async () => {
			const name = await promptDialog('New folder name:', '', 'New Folder');
			if (name?.trim() && currentPath) void runOp({ Op: 'mkdir', Path: remoteJoin(currentPath, name.trim()) });
		}}
		onEdit={() => void openEditor()}
		onOpenRemote={() => {
			if (singleSelected) void callFiles({ Op: 'open_remote', Path: singleSelected.path }).then(() => (status = `Opened ${singleSelected.name} on remote.`));
		}}
		onRename={async () => {
			if (!singleSelected) return;
			const next = await promptDialog('Rename to:', singleSelected.name, 'Rename');
			if (!next?.trim() || next === singleSelected.name) return;
			const sep = remoteSep(singleSelected.path);
			const parent = singleSelected.path.slice(0, singleSelected.path.lastIndexOf(sep) + 1);
			void runOp({ Op: 'rename', Path: singleSelected.path, Destination: parent + next.trim() });
		}}
		onCopy={async () => {
			const dst = await promptDialog(selectedPaths.length === 1 ? 'Full destination path:' : 'Destination folder:', currentPath, 'Copy');
			if (dst?.trim()) void runOp(selectedPaths.length === 1 ? { Op: 'copy', Path: selectedPaths[0], Destination: dst.trim() } : { Op: 'copy', Paths: selectedPaths, Destination: dst.trim() });
		}}
		onMove={async () => {
			const dst = await promptDialog(selectedPaths.length === 1 ? 'Full destination path:' : 'Destination folder:', currentPath, 'Move');
			if (dst?.trim()) void runOp(selectedPaths.length === 1 ? { Op: 'move', Path: selectedPaths[0], Destination: dst.trim() } : { Op: 'move', Paths: selectedPaths, Destination: dst.trim() });
		}}
		onZip={async () => {
			const name = await promptDialog('Archive filename:', 'archive.zip', 'Create Archive');
			if (name?.trim() && currentPath) void runOp({ Op: 'zip', Paths: selectedPaths, Destination: remoteJoin(currentPath, name.trim()) });
		}}
		onExtract={async () => {
			if (!singleSelected) return;
			const dst = await promptDialog('Extraction directory:', currentPath, 'Extract Archive');
			if (dst?.trim()) void runOp({ Op: 'extract', Path: singleSelected.path, Destination: dst.trim() });
		}}
		onDelete={async () => {
			if (selectedPaths.length && (await confirmDialog(`Permanently delete ${selectedPaths.length} selected item(s)?`, 'Delete Files'))) void runOp({ Op: 'delete', Paths: selectedPaths });
		}}
	/>

	{#if transfer}
		<div class="shrink-0 border-b border-border bg-surface-alt/50 px-3 py-1.5 space-y-1 text-xs tabular-nums">
			<div class="flex items-center justify-between gap-2">
				<span class="truncate font-medium text-foreground">{transfer.label}</span>
				<span class="shrink-0 text-muted-foreground">
					{transfer.total > 0
						? `${formatBytes(transfer.rx)} / ${formatBytes(transfer.total)} (${Math.min(100, Math.round((transfer.rx / transfer.total) * 100))}%)`
						: formatBytes(transfer.rx)}
				</span>
			</div>
			<div class="h-1.5 w-full rounded-sm bg-background overflow-hidden">
				<div
					class="h-full bg-primary transition-[width] duration-100"
					style={`width: ${transfer.total > 0 ? Math.min(100, Math.round((transfer.rx / transfer.total) * 100)) : 100}%`}
				></div>
			</div>
		</div>
	{/if}

	<div class="flex-1 overflow-y-auto">
		<table class="w-full text-xs">
			<thead class="sticky top-0 bg-surface-alt text-muted-foreground border-b border-border">
				<tr>
					<th class="w-9 px-2 py-2 text-center align-middle">
						<input
							type="checkbox"
							checked={filteredEntries.length > 0 && selectedPaths.length === filteredEntries.length}
							onchange={() => (selectedPaths = selectedPaths.length === filteredEntries.length ? [] : filteredEntries.map((e) => e.path))}
							class="accent-primary align-middle"
						/>
					</th>
					<th class="text-left px-3 py-2 font-medium align-middle">Name</th>
					<th class="text-right px-3 py-2 font-medium align-middle">Size</th>
					<th class="text-left px-3 py-2 font-medium align-middle">Permissions</th>
					<th class="text-left px-3 py-2 font-medium align-middle">Modified</th>
				</tr>
			</thead>
			<tbody class="divide-y divide-border/60">
				{#each filteredEntries as e (e.path)}
					<tr
						onclick={() => { if (e.dir) void listDir(e.path); }}
						ondblclick={() => { if (!e.dir) void openEditor(e); }}
						class={`select-none ${selectedPaths.includes(e.path) ? 'bg-primary/15' : 'hover:bg-surface-alt/60'}`}
					>
						<td class="px-2 py-1.5 text-center align-middle" onclick={(ev) => ev.stopPropagation()}>
							<input type="checkbox" checked={selectedPaths.includes(e.path)} onchange={() => toggleRow(e.path, true)} class="accent-primary align-middle" />
						</td>
						<td class="px-3 py-1.5 font-medium align-middle">
							<div class="flex items-center gap-2 min-w-0">
								{#if e.dir}<Folder class="h-4 w-4 text-primary shrink-0" />{:else}<File class="h-4 w-4 text-muted-foreground shrink-0" />{/if}
								<span class="truncate">{e.name}</span>
							</div>
						</td>
						<td class="px-3 py-1.5 text-right text-muted-foreground align-middle">{e.dir ? 'Folder' : formatBytes(e.size)}</td>
						<td class="px-3 py-1.5 font-mono text-[11px] text-muted-foreground align-middle">{e.mode || '-'}</td>
						<td class="px-3 py-1.5 text-muted-foreground align-middle">{e.mod_time && e.mod_time > 0 ? new Date(e.mod_time * 1000).toLocaleString() : '-'}</td>
					</tr>
				{:else}
					<tr><td colspan="5" class="px-3 py-10 text-center text-muted-foreground">{status}</td></tr>
				{/each}
			</tbody>
		</table>
	</div>

	<div class="shrink-0 h-8 border-t border-border px-3 text-xs text-muted-foreground flex items-center justify-between">
		<span class="truncate">{status}</span>
		{#if selectedPaths.length > 0}<span class="shrink-0">{selectedPaths.length} selected</span>{/if}
	</div>
</div>

<Modal bind:open={editorOpen} title={`Edit File: ${editorPath}`} widthClass="max-w-4xl" onclose={() => (editorOpen = false)}>
	<textarea
		bind:value={editorContent}
		rows="22"
		class="w-full rounded border border-border bg-background p-3 text-xs font-mono text-foreground focus:outline-none focus:ring-1 focus:ring-ring"
	></textarea>
	{#snippet footer()}
		<Button variant="ghost" onclick={() => (editorOpen = false)}>Cancel</Button>
		<Button variant="default" onclick={saveEditor} disabled={editorSaving}>{editorSaving ? 'Saving...' : 'Save Remote File'}</Button>
	{/snippet}
</Modal>
