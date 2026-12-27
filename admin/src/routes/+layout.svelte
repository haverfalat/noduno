<script lang="ts">
	import '../app.css';
	import { onMount, untrack } from 'svelte';
	import { afterNavigate } from '$app/navigation';
	import { Menu } from 'lucide-svelte';
	import type { Snippet } from 'svelte';
	import { page } from '$app/stores';
	import { base } from '$app/paths';
	import { auth } from '$stores/auth.svelte';
	import { inventory } from '$stores/inventory.svelte';
	import { isTauriDesktop } from '$utils/windows';
	import Sidebar from '$components/layout/Sidebar.svelte';
	import LoginView from '$components/auth/LoginView.svelte';
	import CommandPalette from '$components/common/CommandPalette.svelte';
	import DialogHost from '$components/common/DialogHost.svelte';
	import BgTaskBar from '$components/layout/BgTaskBar.svelte';
	import UpdateBanner from '$components/layout/UpdateBanner.svelte';
	import { bgTasks } from '$stores/bgTasks.svelte';

	let { children }: { children?: Snippet } = $props();

	onMount(() => auth.watchSession());

	onMount(() => {
		if (!isTauriDesktop() && window.isSecureContext && 'serviceWorker' in navigator) {
			void navigator.serviceWorker.register(`${base}/console-worker.js`).catch(() => {});
		}
	});

	$effect(() => {
		const scope = auth.taskScope;
		if (scope) return untrack(() => bgTasks.connect(scope));
	});

	let menuOpen = $state(false);
	afterNavigate(() => { menuOpen = false; });

	const isDeviceWindow = $derived.by(() => {
		const p = $page.url.pathname;
		const rel = p.startsWith(base) ? p.slice(base.length) : p;
		return /^\/devices\/\d+/.test(rel) || rel === '/audio';
	});

	$effect(() => {
		const signedIn = auth.authenticated;
		untrack(() => {
			if (signedIn) {
				void inventory.refresh();
				inventory.startWatch();
			} else {
				inventory.stopWatch();
			}
		});
	});

	$effect(() => {
		if (typeof window === 'undefined' || !isTauriDesktop() || isDeviceWindow) return;
		const invoke = (window as unknown as { __TAURI_INTERNALS__?: { invoke?: (cmd: string, args?: unknown) => Promise<unknown> } })
			.__TAURI_INTERNALS__?.invoke;
		if (!invoke) return;
		if (auth.authenticated) {
			void invoke('plugin:window|maximize', { label: 'main' }).catch(() => {});
		} else {
			void invoke('plugin:window|unmaximize', { label: 'main' })
				.then(() => invoke('plugin:window|set_size', { label: 'main', value: { Logical: { width: 440, height: 540 } } }))
				.then(() => invoke('plugin:window|center', { label: 'main' }))
				.catch(() => {});
		}
	});

	$effect(() => {
		if (typeof window === 'undefined') return;
		const onWake = () => {
			if (auth.authenticated && document.visibilityState === 'visible') {
				void inventory.refresh(true);
			}
		};
		window.addEventListener('focus', onWake);
		document.addEventListener('visibilitychange', onWake);
		return () => {
			window.removeEventListener('focus', onWake);
			document.removeEventListener('visibilitychange', onWake);
		};
	});

	$effect(() => {
		if (typeof window === 'undefined' || !isTauriDesktop()) return;
		const onContextMenu = (e: MouseEvent) => {
			const el = e.target as HTMLElement | null;
			if (el?.closest('input, textarea, pre, code, .select-text, [data-selectable]')) return;
			if (window.getSelection()?.toString()) return;
			e.preventDefault();
		};
		const onKeyDown = (e: KeyboardEvent) => {
			if (e.key === 'F5' || ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'r')) {
				e.preventDefault();
			}
		};
		const onDragPrevent = (e: DragEvent) => {
			if (!e.dataTransfer?.types?.includes('Files')) return;
			const el = e.target as HTMLElement | null;
			if (el?.closest('[data-dropzone]')) return;
			e.preventDefault();
		};
		window.addEventListener('contextmenu', onContextMenu);
		window.addEventListener('keydown', onKeyDown);
		window.addEventListener('dragover', onDragPrevent);
		window.addEventListener('drop', onDragPrevent);
		return () => {
			window.removeEventListener('contextmenu', onContextMenu);
			window.removeEventListener('keydown', onKeyDown);
			window.removeEventListener('dragover', onDragPrevent);
			window.removeEventListener('drop', onDragPrevent);
		};
	});
</script>

{#if !auth.authenticated}
	<LoginView />
{:else if isDeviceWindow}
	<div class="flex flex-col h-screen w-screen overflow-hidden bg-background text-foreground">
		<BgTaskBar />
		<div class="flex-1 min-h-0 overflow-hidden">{@render children?.()}</div>
		<DialogHost />
	</div>
{:else}
	<div class="flex flex-col h-screen w-screen overflow-hidden bg-background text-foreground">
		<UpdateBanner />
		<BgTaskBar />
		<div class="flex flex-1 min-h-0 overflow-hidden">
			<div class={menuOpen ? 'mobile-nav open' : 'mobile-nav'}><Sidebar /></div>
			{#if menuOpen}<button class="nav-scrim md:hidden" aria-label="Close navigation" onclick={() => menuOpen = false}></button>{/if}
			<CommandPalette />
			<DialogHost />
			<main class="flex-1 min-w-0 flex flex-col overflow-hidden">
				<button class="mobile-menu md:hidden" aria-expanded={menuOpen} onclick={() => menuOpen = !menuOpen}><Menu size={20} /> Menu</button>
				<div class="flex-1 min-h-0 overflow-hidden">
					{@render children?.()}
				</div>
				<footer class="h-8 shrink-0 border-t border-border bg-surface px-3 flex items-center justify-between text-xs text-muted-foreground tabular-nums">
					<span class="inline-flex items-center gap-2">
						<span class={`font-medium ${inventory.live ? 'text-success' : 'text-muted-foreground'}`}>{inventory.live ? 'Connected' : 'Reconnecting'}</span>
						<span class="text-border">/</span>
						<span>{inventory.devices.filter((d) => d.Online).length} of {inventory.devices.length} online</span>
					</span>
					<span>{inventory.lastUpdated ? `Updated ${inventory.lastUpdated}` : ''}</span>
				</footer>
			</main>
		</div>
	</div>
{/if}
