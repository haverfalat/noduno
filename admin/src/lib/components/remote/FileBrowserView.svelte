<script lang="ts">
	import { Folder, File as FileIcon, ArrowUpDown, Upload } from 'lucide-svelte';
	import { openSession, type RemoteSession } from '$api/session';
	import {
		downloadRemoteBytes,
		uploadRemoteBytes,
		remoteJoin,
		remoteSep,
		SpeedMeter,
		isTransferCancelled
	} from '$api/files';
	import { saveWithDialog, saveFolderFromZip } from '$utils/save';
	import { confirmDialog, promptDialog } from '$stores/dialog.svelte';
	import Button from '$components/ui/Button.svelte';
	import Modal from '$components/ui/Modal.svelte';
	import FileToolbar from './FileToolbar.svelte';
	import FileTransferPanel, { type ActiveTransfer } from './FileTransferPanel.svelte';
	import { formatBytes, formatSpeed } from '$utils/format';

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

	type SortKey = 'name' | 'size' | 'mod_time';

	let { deviceId, initialPath = '' }: Props = $props();
	let session: RemoteSession | null = null;
	let currentPath = $state('');
	let search = $state('');
	let entries = $state<FileEntry[]>([]);
	let selectedPaths = $state<string[]>([]);
	let status = $state('Loading...');
	let loading = $state(false);
	let sortKey = $state<SortKey>('name');
	let sortAsc = $state(true);
	let transfers = $state<ActiveTransfer[]>([]);
	let dragDepth = $state(0);
	let fileInput = $state<HTMLInputElement | null>(null);
	let folderInput = $state<HTMLInputElement | null>(null);

	let editorOpen = $state(false);
	let editorPath = $state('');
	let editorContent = $state('');
	let editorSaving = $state(false);

	let transferSeq = 0;

	const filteredEntries = $derived.by(() => {
		const q = search.trim().toLowerCase();
		const list = q ? entries.filter((e) => e.name.toLowerCase().includes(q)) : entries;
		return [...list].sort((a, b) => {
			if (a.dir !== b.dir) return a.dir ? -1 : 1;
			let cmp = 0;
			if (sortKey === 'name') cmp = a.name.localeCompare(b.name);
			else if (sortKey === 'size') cmp = (a.size || 0) - (b.size || 0);
			else cmp = (a.mod_time || 0) - (b.mod_time || 0);
			return sortAsc ? cmp : -cmp;
		});
	});
	const selectedEntries = $derived(entries.filter((e) => selectedPaths.includes(e.path)));
	const singleSelected = $derived(selectedEntries.length === 1 ? selectedEntries[0] : null);

	function toggleSort(key: SortKey) {
		if (sortKey === key) sortAsc = !sortAsc;
		else {
			sortKey = key;
			sortAsc = key === 'name';
		}
	}

	function addTransfer(init: Omit<ActiveTransfer, 'id'>): string {
		const id = `xfer-${++transferSeq}`;
		transfers = [...transfers, { ...init, id }];
		return id;
	}

	function updateTransfer(id: string, patch: Partial<ActiveTransfer>) {
		transfers = transfers.map((t) => (t.id === id ? { ...t, ...patch } : t));
	}

	function removeTransfer(id: string) {
		transfers = transfers.filter((t) => t.id !== id);
	}

	async function ensureSession(): Promise<RemoteSession> {
		if (!session) {
			session = await openSession(deviceId, 'files');
			session.onClose(() => (session = null));
		}
		return session;
	}

	async function callFiles(
		req: Record<string, unknown>,
		onProgress?: (packed: number, total: number, currentFile: string) => void
	): Promise<Record<string, unknown>> {
		const s = await ensureSession();
		return new Promise((resolve, reject) => {
			let timer: ReturnType<typeof setTimeout>;
			const reset = () => {
				clearTimeout(timer);
				timer = setTimeout(() => {
					off();
					reject(new Error('File operation timed out'));
				}, 45000);
			};
			const off = s.onMessage((msg) => {
				reset();
				const op = (typeof msg.Op === 'string' && msg.Op) || (typeof msg.op === 'string' && msg.op) || '';
				if (op === 'progress') {
					const packed = typeof msg.Offset === 'number' ? msg.Offset : typeof msg.offset === 'number' ? msg.offset : 0;
					const total = typeof msg.Total === 'number' ? msg.Total : typeof msg.total === 'number' ? msg.total : 0;
					const file = (typeof msg.Path === 'string' && msg.Path) || (typeof msg.path === 'string' && msg.path) || '';
					onProgress?.(packed, total, file);
					return;
				}
				clearTimeout(timer);
				off();
				if (typeof msg.Error === 'string' && msg.Error) reject(new Error(msg.Error));
				else resolve(msg);
			});
			reset();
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
				const timer = setTimeout(() => {
					off();
					reject(new Error('Directory listing timed out'));
				}, 25000);
				const off = s.onMessage((msg) => {
					if (typeof msg.Error === 'string' && msg.Error) {
						clearTimeout(timer);
						off();
						reject(new Error(msg.Error));
						return;
					}
					if (Array.isArray(msg.Entries)) collected.push(...(msg.Entries as FileEntry[]));
					if (msg.Done) {
						clearTimeout(timer);
						off();
						resolve();
					}
				});
				s.send({ Op: 'list', Path: path });
			});
			currentPath = path;
			entries = collected.filter((e) => e && (e.name || e.path));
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
		const label = asFolder ? folderName : filename;
		const controller = new AbortController();
		const startedAt = performance.now();

		const xferId = addTransfer({
			direction: 'download',
			label,
			phase: asZip ? 'archiving' : 'transferring',
			loaded: 0,
			total: !asZip ? selectedEntries[0].size : 0,
			speedBps: 0,
			etaSeconds: -1,
			cancel: () => {
				updateTransfer(xferId, { cancelling: true });
				controller.abort();
			}
		});

		status = asZip ? `Archiving ${selectedEntries.length} item(s)...` : `Downloading ${filename}...`;
		try {
			const bytes = await downloadRemoteBytes(
				deviceId,
				asZip ? 'download-zip' : 'download',
				selectedEntries.map((e) => e.path),
				(rx, total, info) => {
					updateTransfer(xferId, {
						phase: info?.phase ?? 'transferring',
						loaded: rx,
						total,
						speedBps: info?.speedBps ?? 0,
						etaSeconds: info?.etaSeconds ?? -1,
						currentFile: info?.currentFile
					});
					const spd = info && info.speedBps > 0 ? ` · ${formatSpeed(info.speedBps)}` : '';
					if (info?.phase === 'archiving') {
						status =
							total > 0
								? `Archiving ${formatBytes(rx)} / ${formatBytes(total)} (${Math.min(100, Math.round((rx / total) * 100))}%)${spd}`
								: `Archiving ${formatBytes(rx)}${spd}`;
					} else {
						status =
							total > 0
								? `Downloading ${formatBytes(rx)} / ${formatBytes(total)} (${Math.min(100, Math.round((rx / total) * 100))}%)${spd}`
								: `Downloading ${formatBytes(rx)}${spd}`;
					}
				},
				{ signal: controller.signal, label, trackInBg: false }
			);

			updateTransfer(xferId, {
				phase: 'saving',
				currentFile: asFolder ? `Extracting to folder ${folderName}...` : `Saving ${filename}...`,
				speedBps: 0,
				etaSeconds: -1
			});
			let saved: string | null;
			if (asFolder) {
				saved = await saveFolderFromZip(bytes, folderName);
			} else {
				const copy = new Uint8Array(bytes.byteLength);
				copy.set(bytes);
				saved = await saveWithDialog(new Blob([copy], { type: 'application/octet-stream' }), filename);
			}
			const elapsedSec = Math.max(0.01, (performance.now() - startedAt) / 1000);
			const avgSpd = formatSpeed(bytes.length / elapsedSec);
			status = saved ? `${saved} (${formatBytes(bytes.length)} · ${avgSpd})` : 'Download cancelled.';
		} catch (err) {
			status = isTransferCancelled(err) ? 'Download cancelled.' : err instanceof Error ? err.message : String(err);
		} finally {
			removeTransfer(xferId);
		}
	}

	async function uploadBatch(items: { file: File; relPath: string }[], batchLabel: string) {
		if (items.length === 0 || !currentPath) return;
		const sep = remoteSep(currentPath);
		const totalBytes = items.reduce((sum, item) => sum + item.file.size, 0);
		const controller = new AbortController();
		const meter = new SpeedMeter();
		let completedBytes = 0;
		let uploadedCount = 0;

		const xferId = addTransfer({
			direction: 'upload',
			label: batchLabel,
			phase: 'transferring',
			loaded: 0,
			total: totalBytes,
			speedBps: 0,
			etaSeconds: -1,
			fileIndex: 1,
			fileCount: items.length,
			currentFile: items[0].relPath,
			cancel: () => {
				updateTransfer(xferId, { cancelling: true });
				controller.abort();
			}
		});

		try {
			for (let i = 0; i < items.length; i++) {
				if (controller.signal.aborted) break;
				const { file, relPath } = items[i];
				const parts = relPath.replace(/^[\\/]+/, '').split(/[\\/]/).filter(Boolean);
				const dest = remoteJoin(currentPath, parts.join(sep));

				updateTransfer(xferId, {
					fileIndex: i + 1,
					currentFile: relPath
				});

				await uploadRemoteBytes(
					deviceId,
					dest,
					file,
					(sent) => {
						const loaded = completedBytes + sent;
						const { speedBps, etaSeconds } = meter.sample(loaded, totalBytes);
						updateTransfer(xferId, {
							loaded,
							total: totalBytes,
							speedBps,
							etaSeconds,
							fileIndex: i + 1,
							currentFile: relPath
						});
						const pct = totalBytes > 0 ? Math.min(100, Math.round((loaded / totalBytes) * 100)) : 100;
						const spd = speedBps > 0 ? ` · ${formatSpeed(speedBps)}` : '';
						status = `Uploading (${i + 1}/${items.length}): ${file.name} (${pct}%${spd})`;
					},
					{ signal: controller.signal, label: batchLabel, trackInBg: false }
				);
				completedBytes += file.size;
				uploadedCount++;
			}

			const { elapsedSec, avgBps } = meter.average(completedBytes);
			if (controller.signal.aborted) {
				status =
					uploadedCount > 0
						? `Upload cancelled after ${uploadedCount}/${items.length} file(s).`
						: 'Upload cancelled.';
			} else {
				status = `Uploaded ${items.length} file(s) (${formatBytes(completedBytes)} in ${elapsedSec.toFixed(1)}s · ${formatSpeed(avgBps)}).`;
			}
			await listDir(currentPath);
		} catch (err) {
			if (isTransferCancelled(err)) {
				status =
					uploadedCount > 0
						? `Upload cancelled after ${uploadedCount}/${items.length} file(s).`
						: 'Upload cancelled.';
				if (uploadedCount > 0) await listDir(currentPath);
			} else {
				status = err instanceof Error ? err.message : String(err);
			}
		} finally {
			removeTransfer(xferId);
		}
	}

	async function handleFileUpload(e: Event) {
		const input = e.target as HTMLInputElement;
		const files = Array.from(input.files ?? []);
		input.value = '';
		if (files.length === 0 || !currentPath) return;
		const label = files.length === 1 ? files[0].name : `${files.length} files`;
		await uploadBatch(
			files.map((file) => ({ file, relPath: file.name })),
			label
		);
	}

	async function handleFolderUpload(e: Event) {
		const input = e.target as HTMLInputElement;
		const files = Array.from(input.files ?? []);
		input.value = '';
		if (files.length === 0 || !currentPath) return;
		const firstRel = files[0].webkitRelativePath || files[0].name;
		const rootName = firstRel.split(/[\\/]/)[0] || 'Folder';
		await uploadBatch(
			files.map((file) => ({ file, relPath: file.webkitRelativePath || file.name })),
			rootName
		);
	}

	async function collectDroppedItems(dt: DataTransfer): Promise<{ file: File; relPath: string }[]> {
		const out: { file: File; relPath: string }[] = [];
		const items = Array.from(dt.items ?? []);

		type EntryLike = {
			isFile: boolean;
			isDirectory: boolean;
			name: string;
			file?: (cb: (f: File) => void, err?: (e: unknown) => void) => void;
			createReader?: () => { readEntries: (cb: (entries: EntryLike[]) => void, err?: (e: unknown) => void) => void };
		};

		const walkEntry = async (entry: EntryLike, prefix: string) => {
			if (entry.isFile && entry.file) {
				const f = await new Promise<File | null>((resolve) =>
					entry.file!(
						(file) => resolve(file),
						() => resolve(null)
					)
				);
				if (f) out.push({ file: f, relPath: prefix ? `${prefix}/${entry.name}` : entry.name });
			} else if (entry.isDirectory && entry.createReader) {
				const reader = entry.createReader();
				const nextPrefix = prefix ? `${prefix}/${entry.name}` : entry.name;
				while (true) {
					const batch = await new Promise<EntryLike[]>((resolve) =>
						reader.readEntries(
							(list) => resolve(list),
							() => resolve([])
						)
					);
					if (batch.length === 0) break;
					for (const child of batch) {
						await walkEntry(child, nextPrefix);
					}
				}
			}
		};

		const entriesWithGet = items
			.map((it) => (it as unknown as { webkitGetAsEntry?: () => EntryLike | null }).webkitGetAsEntry?.())
			.filter((e): e is EntryLike => !!e);

		if (entriesWithGet.length > 0) {
			for (const entry of entriesWithGet) {
				await walkEntry(entry, '');
			}
			return out;
		}

		for (const file of Array.from(dt.files ?? [])) {
			out.push({ file, relPath: file.webkitRelativePath || file.name });
		}
		return out;
	}

	function handleDragEnter(e: DragEvent) {
		if (!currentPath || !e.dataTransfer?.types.includes('Files')) return;
		e.preventDefault();
		dragDepth++;
	}

	function handleDragOver(e: DragEvent) {
		if (!currentPath || !e.dataTransfer?.types.includes('Files')) return;
		e.preventDefault();
		if (e.dataTransfer) e.dataTransfer.dropEffect = 'copy';
	}

	function handleDragLeave(e: DragEvent) {
		if (!e.dataTransfer?.types.includes('Files')) return;
		dragDepth = Math.max(0, dragDepth - 1);
	}

	async function handleDrop(e: DragEvent) {
		e.preventDefault();
		dragDepth = 0;
		if (!currentPath || !e.dataTransfer) return;
		const dropped = await collectDroppedItems(e.dataTransfer);
		if (dropped.length === 0) return;
		const label = dropped.length === 1 ? dropped[0].file.name : `${dropped.length} dropped item(s)`;
		await uploadBatch(dropped, label);
	}

	async function openEditor(target?: FileEntry) {
		const item = target ?? singleSelected;
		if (!item || item.dir) return;
		if (item.size > 2 * 1024 * 1024) {
			status = 'File exceeds 2 MB editor limit; use Download instead.';
			return;
		}
		status = `Loading ${item.name}...`;
		try {
			const bytes = await downloadRemoteBytes(deviceId, 'download', [item.path], undefined, {
				trackInBg: false,
				label: item.name
			});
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
			await uploadRemoteBytes(deviceId, editorPath, new TextEncoder().encode(editorContent), undefined, {
				trackInBg: false
			});
			editorOpen = false;
			status = `Saved ${editorPath}.`;
			await listDir(currentPath);
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		} finally {
			editorSaving = false;
		}
	}

	async function runZipRemote() {
		const name = await promptDialog('Archive filename:', 'archive.zip', 'Create Archive');
		if (!name?.trim() || !currentPath) return;
		const meter = new SpeedMeter();
		const xferId = addTransfer({
			direction: 'archive',
			label: name.trim(),
			phase: 'archiving',
			loaded: 0,
			total: 0,
			speedBps: 0,
			etaSeconds: -1,
			cancel: () => {
				updateTransfer(xferId, { cancelling: true });
				session?.close();
				session = null;
			}
		});
		status = `Archiving ${name.trim()}...`;
		try {
			await callFiles(
				{ Op: 'zip', Paths: selectedPaths, Destination: remoteJoin(currentPath, name.trim()) },
				(packed, total, currentFile) => {
					const { speedBps, etaSeconds } = meter.sample(packed, total);
					updateTransfer(xferId, { loaded: packed, total, speedBps, etaSeconds, currentFile });
				}
			);
			await listDir(currentPath);
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		} finally {
			removeTransfer(xferId);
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
			? selectedPaths.includes(path)
				? selectedPaths.filter((x) => x !== path)
				: [...selectedPaths, path]
			: [path];
	}

	$effect(() => {
		if (deviceId) void listDir(initialPath || '');
		return () => {
			session?.close();
			session = null;
		};
	});
</script>

<input bind:this={fileInput} type="file" multiple class="hidden" onchange={handleFileUpload} />
<input bind:this={folderInput} type="file" webkitdirectory class="hidden" onchange={handleFolderUpload} />

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div
	class="relative rounded-md border border-border bg-surface flex flex-col overflow-hidden h-[76vh]"
	ondragenter={handleDragEnter}
	ondragover={handleDragOver}
	ondragleave={handleDragLeave}
	ondrop={handleDrop}
>
	{#if dragDepth > 0 && currentPath}
		<div class="pointer-events-none absolute inset-0 z-30 flex items-center justify-center bg-background/80 backdrop-blur-[1px] p-4">
			<div class="rounded-lg border-2 border-dashed border-primary bg-surface/95 px-6 py-5 text-center space-y-1.5 shadow-lg">
				<Upload class="h-6 w-6 text-primary mx-auto" />
				<div class="text-sm font-semibold text-foreground">Drop files or folders to upload</div>
				<div class="text-xs font-mono text-muted-foreground max-w-md truncate">{currentPath}</div>
			</div>
		</div>
	{/if}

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
			if (name?.trim() && currentPath) {
				editorPath = remoteJoin(currentPath, name.trim());
				editorContent = '';
				editorOpen = true;
			}
		}}
		onMkdir={async () => {
			const name = await promptDialog('New folder name:', '', 'New Folder');
			if (name?.trim() && currentPath) void runOp({ Op: 'mkdir', Path: remoteJoin(currentPath, name.trim()) });
		}}
		onEdit={() => void openEditor()}
		onOpenRemote={() => {
			if (singleSelected)
				void callFiles({ Op: 'open_remote', Path: singleSelected.path }).then(
					() => (status = `Opened ${singleSelected.name} on remote.`)
				);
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
			const dst = await promptDialog(
				selectedPaths.length === 1 ? 'Full destination path:' : 'Destination folder:',
				currentPath,
				'Copy'
			);
			if (dst?.trim())
				void runOp(
					selectedPaths.length === 1
						? { Op: 'copy', Path: selectedPaths[0], Destination: dst.trim() }
						: { Op: 'copy', Paths: selectedPaths, Destination: dst.trim() }
				);
		}}
		onMove={async () => {
			const dst = await promptDialog(
				selectedPaths.length === 1 ? 'Full destination path:' : 'Destination folder:',
				currentPath,
				'Move'
			);
			if (dst?.trim())
				void runOp(
					selectedPaths.length === 1
						? { Op: 'move', Path: selectedPaths[0], Destination: dst.trim() }
						: { Op: 'move', Paths: selectedPaths, Destination: dst.trim() }
				);
		}}
		onZip={() => void runZipRemote()}
		onExtract={async () => {
			if (!singleSelected) return;
			const dst = await promptDialog('Extraction directory:', currentPath, 'Extract Archive');
			if (dst?.trim()) void runOp({ Op: 'extract', Path: singleSelected.path, Destination: dst.trim() });
		}}
		onDelete={async () => {
			if (selectedPaths.length && (await confirmDialog(`Permanently delete ${selectedPaths.length} selected item(s)?`, 'Delete Files')))
				void runOp({ Op: 'delete', Paths: selectedPaths });
		}}
	/>

	<FileTransferPanel {transfers} />

	<div class="flex-1 overflow-y-auto">
		<table class="w-full text-xs">
			<thead class="sticky top-0 bg-surface-alt text-muted-foreground border-b border-border">
				<tr>
					<th class="w-9 px-2 py-2 text-center align-middle">
						<input
							type="checkbox"
							checked={filteredEntries.length > 0 && selectedPaths.length === filteredEntries.length}
							onchange={() =>
								(selectedPaths =
									selectedPaths.length === filteredEntries.length ? [] : filteredEntries.map((e) => e.path))}
							class="accent-primary align-middle"
						/>
					</th>
					<th class="text-left px-3 py-2 font-medium align-middle">
						<button type="button" onclick={() => toggleSort('name')} class="inline-flex items-center gap-1 hover:text-foreground">
							Name <ArrowUpDown class="h-3 w-3 opacity-60" />
						</button>
					</th>
					<th class="text-right px-3 py-2 font-medium align-middle">
						<button type="button" onclick={() => toggleSort('size')} class="inline-flex items-center gap-1 hover:text-foreground">
							Size <ArrowUpDown class="h-3 w-3 opacity-60" />
						</button>
					</th>
					<th class="text-left px-3 py-2 font-medium align-middle">Permissions</th>
					<th class="text-left px-3 py-2 font-medium align-middle">
						<button type="button" onclick={() => toggleSort('mod_time')} class="inline-flex items-center gap-1 hover:text-foreground">
							Modified <ArrowUpDown class="h-3 w-3 opacity-60" />
						</button>
					</th>
				</tr>
			</thead>
			<tbody class="divide-y divide-border/60">
				{#each filteredEntries as e (e.path)}
					<tr
						onclick={() => {
							if (e.dir) void listDir(e.path);
						}}
						ondblclick={() => {
							if (!e.dir) void openEditor(e);
						}}
						class={`select-none ${selectedPaths.includes(e.path) ? 'bg-primary/15' : 'hover:bg-surface-alt/60'}`}
					>
						<td class="px-2 py-1.5 text-center align-middle" onclick={(ev) => ev.stopPropagation()}>
							<input
								type="checkbox"
								checked={selectedPaths.includes(e.path)}
								onchange={() => toggleRow(e.path, true)}
								class="accent-primary align-middle"
							/>
						</td>
						<td class="px-3 py-1.5 font-medium align-middle">
							<div class="flex items-center gap-2 min-w-0">
								{#if e.dir}<Folder class="h-4 w-4 text-primary shrink-0" />{:else}<FileIcon class="h-4 w-4 text-muted-foreground shrink-0" />{/if}
								<span class="truncate">{e.name}</span>
							</div>
						</td>
						<td class="px-3 py-1.5 text-right text-muted-foreground align-middle">
							{e.dir ? 'Folder' : formatBytes(e.size)}
						</td>
						<td class="px-3 py-1.5 font-mono text-[11px] text-muted-foreground align-middle">{e.mode || '-'}</td>
						<td class="px-3 py-1.5 text-muted-foreground align-middle">
							{e.mod_time && e.mod_time > 0 ? new Date(e.mod_time * 1000).toLocaleString() : '-'}
						</td>
					</tr>
				{:else}
					<tr><td colspan="5" class="px-3 py-10 text-center text-muted-foreground">{status}</td></tr>
				{/each}
			</tbody>
		</table>
	</div>

	<div class="shrink-0 h-8 border-t border-border px-3 text-xs text-muted-foreground flex items-center justify-between gap-2">
		<span class="truncate">{status}</span>
		<div class="shrink-0 flex items-center gap-3">
			{#if currentPath}
				<span class="hidden sm:inline text-[11px] opacity-75">Drop files or folders to upload</span>
			{/if}
			{#if selectedPaths.length > 0}
				<span>{selectedPaths.length} selected</span>
			{/if}
		</div>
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
		<Button variant="default" onclick={saveEditor} disabled={editorSaving}>
			{editorSaving ? 'Saving...' : 'Save Remote File'}
		</Button>
	{/snippet}
</Modal>
