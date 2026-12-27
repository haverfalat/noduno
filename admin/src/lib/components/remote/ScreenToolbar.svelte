<script lang="ts">
	import {
		Play,
		Square,
		Maximize2,
		RefreshCw,
		Camera,
		Video,
		ClipboardPaste,
		Keyboard,
		Volume2,
		VolumeX
	} from 'lucide-svelte';
	import Button from '$components/ui/Button.svelte';
	import Select from '$components/ui/Select.svelte';
	import {
		SCREEN_PRESETS,
		FPS_OPTIONS,
		QUALITY_OPTIONS,
		SCALE_OPTIONS,
		LAYOUT_OPTIONS,
		SHORTCUT_KEYS,
		formatDisplayLabel
	} from './screenPresets';

	interface DisplayInfo {
		id: number;
		name: string;
		width: number;
		height: number;
		primary: boolean;
	}

	interface Props {
		protocol?: 'native' | 'rdp' | 'vnc';
		connected: boolean;
		connecting: boolean;
		compact: boolean;
		showSysAudio: boolean;
		displays: DisplayInfo[];
		selectedDisplay: number;
		layout: string;
		preset: string;
		fps: number;
		quality: number;
		scale: number;
		compression: 'jpeg' | 'png' | 'h264';
		h264Supported?: boolean;
		actualSize: boolean;
		controlOn: boolean;
		syncClipboard: boolean;
		sysAudioOn: boolean;
		recording: boolean;
		hasFrame: boolean;
		onProtocolChange?: (p: 'native' | 'rdp' | 'vnc') => void;
		onConnect: () => void;
		onDisconnect: () => void;
		onPreset: (name: string) => void;
		onConfig: () => void;
		onRefreshDisplays: () => void;
		onPasteClipboard: () => void;
		onToggleSysAudio: () => void;
		onShortcut: (item: { key: string; modifiers?: string[] }) => void;
		onSnapshot: () => void;
		onToggleRecord: () => void;
		onFullscreen: () => void;
	}

	let {
		protocol = 'native',
		connected,
		connecting,
		compact,
		showSysAudio,
		displays,
		selectedDisplay = $bindable(),
		layout = $bindable(),
		preset,
		fps = $bindable(),
		quality = $bindable(),
		scale = $bindable(),
		compression = $bindable(),
		h264Supported = false,
		actualSize = $bindable(),
		controlOn = $bindable(),
		syncClipboard = $bindable(),
		sysAudioOn,
		recording,
		hasFrame,
		onProtocolChange,
		onConnect,
		onDisconnect,
		onPreset,
		onConfig,
		onRefreshDisplays,
		onPasteClipboard,
		onToggleSysAudio,
		onShortcut,
		onSnapshot,
		onToggleRecord,
		onFullscreen
	}: Props = $props();

	let keysMenuOpen = $state(false);
</script>

<div class="shrink-0 border-b border-border px-2.5 py-2 flex flex-wrap items-center gap-1.5">
	{#if !connected}
		<Button size="sm" variant="default" onclick={onConnect} disabled={connecting}>
			<Play class="h-3.5 w-3.5" /> {connecting ? 'Connecting...' : protocol === 'native' ? 'Reconnect' : 'Connect'}
		</Button>
	{:else}
		<Button size="sm" variant="destructive" onclick={onDisconnect}>
			<Square class="h-3.5 w-3.5" /> Stop
		</Button>
	{/if}

	{#if !compact && onProtocolChange}
		<Select
			value={protocol}
			onchange={(e) => onProtocolChange((e.target as HTMLSelectElement).value as 'native' | 'rdp' | 'vnc')}
			aria-label="Remote protocol"
			class="w-auto min-w-20"
		>
			<option value="native">Native</option>
			<option value="rdp">RDP</option>
			<option value="vnc">VNC</option>
		</Select>
	{/if}

	{#if protocol === 'native'}
		<Select value={preset} onchange={(e) => onPreset((e.target as HTMLSelectElement).value)} class="w-auto min-w-28">
			{#each SCREEN_PRESETS as p}<option value={p.name}>{p.name}</option>{/each}
		</Select>

		<Select bind:value={selectedDisplay} disabled={layout !== 'single' || displays.length === 0} onchange={onConfig} class="w-auto min-w-36">
			{#if displays.length === 0}
				<option value={0}>Primary Display</option>
			{:else}
				{#each displays as d, idx (d.id)}<option value={d.id}>{formatDisplayLabel(idx, d)}</option>{/each}
			{/if}
		</Select>

		<Button size="sm" variant="ghost" title="Refresh displays" onclick={onRefreshDisplays} disabled={!connected}>
			<RefreshCw class="h-3.5 w-3.5" />
		</Button>

		{#if displays.length > 1}
			<Select bind:value={layout} onchange={onConfig} class="w-auto">
				{#each LAYOUT_OPTIONS as opt}<option value={opt.value}>{opt.label}</option>{/each}
			</Select>
		{/if}

		{#if !compact}
			<Select bind:value={fps} onchange={onConfig} class="w-auto">
				{#each FPS_OPTIONS as f}<option value={f}>{f} FPS</option>{/each}
			</Select>
			<Select bind:value={quality} onchange={onConfig} class="w-auto">
				{#each QUALITY_OPTIONS as q}<option value={q}>{q}%</option>{/each}
			</Select>
			<Select bind:value={scale} onchange={onConfig} class="w-auto">
				{#each SCALE_OPTIONS as sc}<option value={sc.value}>{sc.label}</option>{/each}
			</Select>
			<Select bind:value={compression} onchange={onConfig} class="w-auto">
				<option value="jpeg">JPEG</option>
				<option value="png">PNG</option>
				{#if h264Supported}
					<option value="h264">H.264 (HW)</option>
				{/if}
			</Select>
		{/if}
	{:else if protocol === 'rdp' && !compact}
		<Select bind:value={quality} onchange={onConfig} class="w-auto">
			{#each QUALITY_OPTIONS as q}<option value={q}>{q}%</option>{/each}
		</Select>
	{/if}

	<label class="inline-flex items-center gap-1.5 px-2 h-7 text-xs text-foreground cursor-pointer select-none">
		<input type="checkbox" bind:checked={actualSize} class="accent-primary" /> Actual size
	</label>
	<label class="inline-flex items-center gap-1.5 px-2 h-7 text-xs text-foreground cursor-pointer select-none">
		<input type="checkbox" bind:checked={controlOn} class="accent-primary" /> Control
	</label>
	{#if protocol !== 'vnc'}
		<label class="inline-flex items-center gap-1.5 px-2 h-7 text-xs text-foreground cursor-pointer select-none">
			<input type="checkbox" bind:checked={syncClipboard} onchange={onConfig} class="accent-primary" /> Clipboard
		</label>

		<Button size="sm" variant="secondary" onclick={onPasteClipboard} disabled={!connected} title="Paste local clipboard to remote">
			<ClipboardPaste class="h-3.5 w-3.5" /> Paste
		</Button>
	{/if}

	{#if protocol === 'native' && showSysAudio}
		<Button size="sm" variant={sysAudioOn ? 'default' : 'secondary'} onclick={onToggleSysAudio} disabled={!connected}>
			{#if sysAudioOn}<Volume2 class="h-3.5 w-3.5" /> Audio On{:else}<VolumeX class="h-3.5 w-3.5" /> Audio{/if}
		</Button>
	{/if}

	<div class="relative">
		<Button size="sm" variant="secondary" onclick={() => (keysMenuOpen = !keysMenuOpen)} disabled={!connected}>
			<Keyboard class="h-3.5 w-3.5" /> Keys
		</Button>
		{#if keysMenuOpen}
			<div class="absolute right-0 mt-1 w-48 rounded border border-border bg-surface shadow-lg z-30 py-1">
				{#each protocol === 'vnc' ? SHORTCUT_KEYS.filter((k) => k.label === 'Ctrl+Alt+Del') : SHORTCUT_KEYS as item}
					<button
						type="button"
						onclick={() => { keysMenuOpen = false; onShortcut(item); }}
						class="w-full text-left px-3 py-1.5 text-xs text-foreground hover:bg-surface-alt"
					>
						{item.label}
					</button>
				{/each}
			</div>
		{/if}
	</div>

	<Button size="sm" variant="secondary" onclick={onSnapshot} disabled={!hasFrame}>
		<Camera class="h-3.5 w-3.5" /> Screenshot
	</Button>
	<Button size="sm" variant={recording ? 'destructive' : 'secondary'} onclick={onToggleRecord} disabled={!hasFrame && !recording}>
		<Video class="h-3.5 w-3.5" /> {recording ? 'Stop Rec' : 'Record'}
	</Button>
	<Button size="sm" variant="outline" onclick={onFullscreen} class="ml-auto">
		<Maximize2 class="h-3.5 w-3.5" /> Fullscreen
	</Button>
</div>
