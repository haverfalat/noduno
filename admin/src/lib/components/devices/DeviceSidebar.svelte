<script lang="ts">
	import {
		Home,
		Eye,
		Monitor,
		Camera,
		Volume2,
		PlayCircle,
		Terminal,
		FolderOpen,
		Clipboard,
		MessageSquare,
		List,
		CheckSquare,
		HardDrive,
		Database,
		Cpu,
		Network,
		Search,
		AppWindow,
		FileSearch,
		Image,
		Activity,
		FileText,
		Settings
	} from 'lucide-svelte';
	import { cn } from '$utils/cn';

	interface Props {
		activeTab: string;
		headless?: boolean;
		onSelect: (id: string) => void;
	}

	let { activeTab, headless = false, onSelect }: Props = $props();

	const guiOnlyIds = new Set(['surveillance', 'desktop', 'camera', 'audio', 'media', 'clipboard', 'popups', 'apps', 'screenshots']);

	const sections = [
		{
			title: 'Live & Media',
			items: [
				{ id: 'overview', label: 'Overview', icon: Home },
				{ id: 'surveillance', label: 'Surveillance', icon: Eye },
				{ id: 'desktop', label: 'Remote Desktop', icon: Monitor },
				{ id: 'rdp', label: 'RDP Login', icon: Monitor },
				{ id: 'vnc', label: 'VNC Viewer', icon: Monitor },
				{ id: 'camera', label: 'Camera', icon: Camera },
				{ id: 'audio', label: 'Audio', icon: Volume2 },
				{ id: 'media', label: 'Media Player', icon: PlayCircle }
			]
		},
		{
			title: 'Access',
			items: [
				{ id: 'terminal', label: 'Terminal', icon: Terminal },
				{ id: 'files', label: 'Files', icon: FolderOpen },
				{ id: 'clipboard', label: 'Clipboard', icon: Clipboard },
				{ id: 'popups', label: 'Popups', icon: MessageSquare }
			]
		},
		{
			title: 'System',
			items: [
				{ id: 'processes', label: 'Processes', icon: List },
				{ id: 'services', label: 'Services', icon: CheckSquare },
				{ id: 'storage', label: 'Storage', icon: HardDrive },
				{ id: 'registry', label: 'Registry / Config', icon: Database },
				{ id: 'hardware', label: 'Hardware', icon: Cpu }
			]
		},
		{
			title: 'Network',
			items: [
				{ id: 'network', label: 'Port Forward & VPN', icon: Network },
				{ id: 'diagnostics', label: 'Diagnostics & Location', icon: Search }
			]
		},
		{
			title: 'Logs & Config',
			items: [
				{ id: 'apps', label: 'Applications', icon: AppWindow },
				{ id: 'disk', label: 'Disk Activity', icon: FileSearch },
				{ id: 'screenshots', label: 'Screenshots', icon: Image },
				{ id: 'metrics', label: 'Metrics', icon: Activity },
				{ id: 'audit', label: 'Audit Log', icon: FileText },
				{ id: 'config', label: 'Agent Settings', icon: Settings }
			]
		}
	];
</script>

<select class="md:hidden shrink-0 m-2 h-9 rounded-[4px] border border-border bg-surface px-2 text-xs text-foreground" aria-label="Device tool" value={activeTab} onchange={(e) => onSelect(e.currentTarget.value)}>
	{#each sections as section}
		<optgroup label={section.title}>{#each section.items as item}<option value={item.id}>{item.label}{headless && guiOnlyIds.has(item.id) ? ' (Headless)' : ''}</option>{/each}</optgroup>
	{/each}
</select>
<aside class="hidden md:block w-56 shrink-0 border-r border-border bg-surface overflow-y-auto px-2.5 py-3 space-y-4 select-none">
	{#each sections as section}
		<div class="space-y-0.5">
			<div class="px-2 pb-1 text-xs font-medium text-muted-foreground/80">
				{section.title}
			</div>
			{#each section.items as item}
				<button
					type="button"
					onclick={() => onSelect(item.id)}
					class={cn(
						'w-full flex items-center gap-2.5 h-8.5 rounded px-2.5 text-xs font-medium leading-normal transition-colors duration-100 cursor-default text-left',
						activeTab === item.id
							? 'bg-surface-alt text-foreground'
							: 'text-muted-foreground hover:bg-surface-alt/60 hover:text-foreground'
					)}
				>
					<item.icon class="h-4 w-4 shrink-0 opacity-80" />
					<span class="truncate">{item.label}</span>
					{#if headless && guiOnlyIds.has(item.id)}
						<span class="ml-auto text-[10px] text-muted-foreground/70">N/A</span>
					{/if}
				</button>
			{/each}
		</div>
	{/each}
</aside>
