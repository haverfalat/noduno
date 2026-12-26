<script lang="ts">
	import { page } from '$app/stores';
	import { base } from '$app/paths';
	import {
		Computer,
		Folder,
		SlidersHorizontal,
		Layers,
		CalendarClock,
		Download,
		Upload,
		FileText,
		Shield,
		Sun,
		Moon,
		KeyRound,
		LogOut,
		RefreshCw,
		Pin
	} from 'lucide-svelte';
	import { api } from '$api/client';
	import { auth } from '$stores/auth.svelte';
	import { inventory } from '$stores/inventory.svelte';
	import { themeStore } from '$stores/theme.svelte';
	import { isTauriDesktop } from '$utils/windows';
	import Modal from '$components/ui/Modal.svelte';
	import Button from '$components/ui/Button.svelte';
	import Input from '$components/ui/Input.svelte';
	import { cn } from '$utils/cn';

	let pwOpen = $state(false);
	let curPw = $state('');
	let nextPw = $state('');
	let pwMsg = $state('');
	let shortcutMsg = $state('');

	async function installShortcut() {
		shortcutMsg = '';
		const inv = (window as unknown as { __TAURI_INTERNALS__?: { invoke?: (c: string, a?: unknown) => Promise<unknown> } })
			.__TAURI_INTERNALS__?.invoke;
		if (!inv) return;
		try {
			await inv('install_start_menu_shortcut');
			shortcutMsg = 'Added to Start Menu';
			setTimeout(() => { shortcutMsg = ''; }, 3000);
		} catch (err) {
			shortcutMsg = err instanceof Error ? err.message : String(err);
		}
	}

	async function savePassword() {
		pwMsg = '';
		try {
			await api.post('/me/password', { current_password: curPw, new_password: nextPw });
			pwOpen = false;
			curPw = '';
			nextPw = '';
		} catch (err) {
			pwMsg = err instanceof Error ? err.message : String(err);
		}
	}

	const navItems = [
		{ path: '/devices', label: 'Devices', icon: Computer },
		{ path: '/groups', label: 'Groups', icon: Folder },
		{ path: '/profiles', label: 'Profiles', icon: SlidersHorizontal },
		{ path: '/bulk', label: 'Bulk Jobs', icon: Layers },
		{ path: '/schedules', label: 'Schedules', icon: CalendarClock },
		{ path: '/exports', label: 'Exports', icon: Download },
		{ path: '/updates', label: 'Updates', icon: Upload },
		{ path: '/audit', label: 'Audit Log', icon: FileText },
		{ path: '/iam', label: 'Access Control', icon: Shield, adminOnly: true }
	];

	function fullHref(path: string): string {
		return `${base}${path}`;
	}

	function isActive(path: string, pathname: string): boolean {
		const rel = pathname.startsWith(base) ? pathname.slice(base.length) || '/' : pathname;
		if (path === '/devices') return rel === '/' || rel.startsWith('/devices');
		return rel.startsWith(path);
	}

	function toggleTheme() {
		themeStore.set(themeStore.mode === 'dark' ? 'light' : 'dark');
	}
</script>

<aside class="w-52 shrink-0 border-r border-border bg-surface flex flex-col h-full select-none">
	<div class="flex items-center justify-between px-3 h-11 border-b border-border">
		<div class="flex items-center gap-2 font-semibold text-[13px] text-foreground">
			<img src={`${base}/icon.png`} alt="Noduno" class="h-5 w-5 rounded-[3px] object-contain" />
			<span>Noduno</span>
		</div>
		<button
			type="button"
			title="Refresh inventory"
			onclick={() => inventory.refresh()}
			class="inline-flex items-center justify-center h-7 w-7 rounded-[4px] text-muted-foreground hover:bg-surface-alt hover:text-foreground cursor-default"
		>
			<RefreshCw class={cn('h-3.5 w-3.5', inventory.loading && 'animate-spin')} />
		</button>
	</div>

	<nav class="flex-1 overflow-y-auto px-2 py-2 space-y-0.5">
		{#each navItems as item}
			{#if !item.adminOnly || auth.admin}
				{@const active = isActive(item.path, $page.url.pathname)}
				<a
					href={fullHref(item.path)}
					class={cn(
						'flex items-center gap-2.5 h-8 rounded-[4px] px-2.5 text-[13px] font-medium leading-normal transition-colors duration-75 cursor-default',
						active
							? 'bg-surface-alt text-foreground'
							: 'text-muted-foreground hover:bg-surface-alt/55 hover:text-foreground'
					)}
				>
					<item.icon class="h-4 w-4 shrink-0 opacity-80" />
					<span class="truncate">{item.label}</span>
				</a>
			{/if}
		{/each}
	</nav>

	<div class="border-t border-border p-2 space-y-0.5">
		<div class="px-2.5 py-1 text-xs text-muted-foreground truncate" title={auth.server}>
			{auth.username}
		</div>
		<button
			type="button"
			onclick={toggleTheme}
			class="w-full flex items-center gap-2.5 h-7.5 rounded-[4px] px-2.5 text-[13px] leading-normal text-muted-foreground hover:bg-surface-alt/55 hover:text-foreground cursor-default"
		>
			{#if themeStore.mode === 'dark'}
				<Sun class="h-3.5 w-3.5 shrink-0 opacity-80" /> <span>Light theme</span>
			{:else}
				<Moon class="h-3.5 w-3.5 shrink-0 opacity-80" /> <span>Dark theme</span>
			{/if}
		</button>
		<button
			type="button"
			onclick={() => (pwOpen = true)}
			class="w-full flex items-center gap-2.5 h-7.5 rounded-[4px] px-2.5 text-[13px] leading-normal text-muted-foreground hover:bg-surface-alt/55 hover:text-foreground cursor-default"
		>
			<KeyRound class="h-3.5 w-3.5 shrink-0 opacity-80" /> <span>Password</span>
		</button>
		{#if isTauriDesktop()}
			<button
				type="button"
				onclick={installShortcut}
				class="w-full flex items-center gap-2.5 h-7.5 rounded-[4px] px-2.5 text-[13px] leading-normal text-muted-foreground hover:bg-surface-alt/55 hover:text-foreground cursor-default"
			>
				<Pin class="h-3.5 w-3.5 shrink-0 opacity-80" /> <span class="truncate">{shortcutMsg || 'Install to Start Menu'}</span>
			</button>
		{/if}
		<button
			type="button"
			onclick={() => auth.logout()}
			class="w-full flex items-center gap-2.5 h-7.5 rounded-[4px] px-2.5 text-[13px] leading-normal text-muted-foreground hover:bg-surface-alt/55 hover:text-destructive cursor-default"
		>
			<LogOut class="h-3.5 w-3.5 shrink-0 opacity-80" /> <span>Sign out</span>
		</button>
	</div>
</aside>

<Modal bind:open={pwOpen} title="Change Own Password" widthClass="max-w-sm" onclose={() => (pwOpen = false)}>
	<div class="space-y-3">
		<Input bind:value={curPw} type="password" placeholder="Current password" />
		<Input bind:value={nextPw} type="password" placeholder="New password (12-72 bytes)" />
		{#if pwMsg}<div class="text-xs text-destructive">{pwMsg}</div>{/if}
	</div>
	{#snippet footer()}
		<Button variant="ghost" onclick={() => (pwOpen = false)}>Cancel</Button>
		<Button variant="default" onclick={savePassword} disabled={nextPw.length < 12}>Update</Button>
	{/snippet}
</Modal>
