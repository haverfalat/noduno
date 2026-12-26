<script lang="ts">
	import {
		ArrowUp,
		HardDrive,
		RefreshCw,
		Upload,
		FolderUp,
		Download,
		FilePlus,
		FolderPlus,
		FileCode,
		ExternalLink,
		Edit3,
		Copy,
		Move,
		Archive,
		PackageOpen,
		Trash2
	} from 'lucide-svelte';
	import Button from '$components/ui/Button.svelte';
	import Input from '$components/ui/Input.svelte';

	interface Props {
		currentPath: string;
		search: string;
		loading: boolean;
		selectedCount: number;
		singleIsFile: boolean;
		singleIsDir: boolean;
		onGoUp: () => void;
		onRoots: () => void;
		onNavigate: () => void;
		onRefresh: () => void;
		onUpload: () => void;
		onUploadFolder: () => void;
		onDownload: () => void;
		onDownloadFolder: () => void;
		onNewFile: () => void;
		onMkdir: () => void;
		onEdit: () => void;
		onOpenRemote: () => void;
		onRename: () => void;
		onCopy: () => void;
		onMove: () => void;
		onZip: () => void;
		onExtract: () => void;
		onDelete: () => void;
	}

	let {
		currentPath = $bindable(),
		search = $bindable(),
		loading,
		selectedCount,
		singleIsFile,
		singleIsDir,
		onGoUp,
		onRoots,
		onNavigate,
		onRefresh,
		onUpload,
		onUploadFolder,
		onDownload,
		onDownloadFolder,
		onNewFile,
		onMkdir,
		onEdit,
		onOpenRemote,
		onRename,
		onCopy,
		onMove,
		onZip,
		onExtract,
		onDelete
	}: Props = $props();

	const hasSingle = $derived(selectedCount === 1);
	const asZip = $derived(selectedCount > 1 || singleIsDir);
</script>

<div class="shrink-0 border-b border-border px-3 py-2 space-y-2">
	<div class="flex flex-wrap items-center gap-1.5">
		<Button size="sm" variant="ghost" onclick={onGoUp}><ArrowUp class="h-3.5 w-3.5" /> Up</Button>
		<Button size="sm" variant="ghost" onclick={onRoots}><HardDrive class="h-3.5 w-3.5" /> Roots</Button>
		<form
			onsubmit={(e) => {
				e.preventDefault();
				onNavigate();
			}}
			class="flex-1 min-w-48 flex items-center gap-1.5"
		>
			<Input bind:value={currentPath} placeholder="Filesystem roots" class="font-mono text-xs flex-1" />
			<Button size="sm" variant="secondary" type="submit" disabled={loading}>Go</Button>
		</form>
		<Input bind:value={search} placeholder="Search files..." class="w-44 text-xs" />
		<Button size="sm" variant="ghost" onclick={onRefresh} disabled={loading} title="Refresh">
			<RefreshCw class={`h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`} />
		</Button>
	</div>

	<div class="flex flex-wrap items-center gap-1.5">
		<Button size="sm" variant="default" onclick={onUpload} disabled={!currentPath}>
			<Upload class="h-3.5 w-3.5" /> Upload
		</Button>
		<Button size="sm" variant="secondary" onclick={onUploadFolder} disabled={!currentPath}>
			<FolderUp class="h-3.5 w-3.5" /> Upload folder
		</Button>
		<Button size="sm" variant="secondary" onclick={onDownload} disabled={selectedCount === 0}>
			<Download class="h-3.5 w-3.5" /> {asZip ? 'Download ZIP' : 'Download'}
		</Button>
		{#if asZip}
			<Button size="sm" variant="secondary" onclick={onDownloadFolder} disabled={selectedCount === 0}>
				<Download class="h-3.5 w-3.5" /> Download Folder
			</Button>
		{/if}
		<Button size="sm" variant="secondary" onclick={onNewFile} disabled={!currentPath}>
			<FilePlus class="h-3.5 w-3.5" /> New file
		</Button>
		<Button size="sm" variant="secondary" onclick={onMkdir} disabled={!currentPath}>
			<FolderPlus class="h-3.5 w-3.5" /> New folder
		</Button>
		<Button size="sm" variant="secondary" onclick={onEdit} disabled={!singleIsFile}>
			<FileCode class="h-3.5 w-3.5" /> Edit
		</Button>
		<Button size="sm" variant="secondary" onclick={onOpenRemote} disabled={!hasSingle}>
			<ExternalLink class="h-3.5 w-3.5" /> Open Remote
		</Button>
		<Button size="sm" variant="secondary" onclick={onRename} disabled={!hasSingle}>
			<Edit3 class="h-3.5 w-3.5" /> Rename
		</Button>
		<Button size="sm" variant="secondary" onclick={onCopy} disabled={selectedCount === 0}>
			<Copy class="h-3.5 w-3.5" /> Copy
		</Button>
		<Button size="sm" variant="secondary" onclick={onMove} disabled={selectedCount === 0}>
			<Move class="h-3.5 w-3.5" /> Move
		</Button>
		<Button size="sm" variant="secondary" onclick={onZip} disabled={selectedCount === 0 || !currentPath}>
			<Archive class="h-3.5 w-3.5" /> ZIP
		</Button>
		<Button size="sm" variant="secondary" onclick={onExtract} disabled={!singleIsFile}>
			<PackageOpen class="h-3.5 w-3.5" /> Extract
		</Button>
		<Button size="sm" variant="destructive" onclick={onDelete} disabled={selectedCount === 0}>
			<Trash2 class="h-3.5 w-3.5" /> Delete
		</Button>
	</div>
</div>
