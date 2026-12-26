<script lang="ts">
	import { base } from '$app/paths';
	import { auth } from '$stores/auth.svelte';
	import { inventory } from '$stores/inventory.svelte';
	import { isTauriDesktop } from '$utils/windows';
	import Button from '$components/ui/Button.svelte';
	import Input from '$components/ui/Input.svelte';

	let server = $state(auth.server || 'http://127.0.0.1:8787');
	let username = $state(auth.username || 'admin');
	let password = $state(auth.remember ? auth.savedPassword : '');
	let remember = $state(auth.remember);
	let busy = $state(false);
	let error = $state('');
	let shortcutMsg = $state('');
	let embeddedChecked = false;

	$effect(() => {
		if (embeddedChecked || !isTauriDesktop()) return;
		embeddedChecked = true;
		const inv = (window as unknown as { __TAURI_INTERNALS__?: { invoke?: (c: string, a?: unknown) => Promise<unknown> } })
			.__TAURI_INTERNALS__?.invoke;
		if (!inv) return;
		void inv('get_embedded_server').then((val) => {
			if (typeof val === 'string' && val.trim() && (!server || server === 'http://127.0.0.1:8787')) {
				server = val.trim();
			}
		}).catch(() => {});
	});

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

	async function doLogin() {
		busy = true;
		error = '';
		try {
			await auth.login(server, username, password, remember);
			await inventory.refresh();
			inventory.startWatch();
		} catch (err) {
			error = err instanceof Error ? err.message : String(err);
		} finally {
			busy = false;
		}
	}

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		await doLogin();
	}
</script>

<div class="min-h-screen flex items-center justify-center bg-background p-6">
	<form
		onsubmit={submit}
		class="w-full max-w-sm rounded-md border border-border bg-surface p-6 space-y-5"
	>
		<div class="flex items-center gap-2.5">
			<img src={`${base}/icon.png`} alt="Noduno" class="h-7 w-7 rounded object-contain" />
			<h1 class="text-base font-semibold text-foreground">Noduno</h1>
		</div>

		<div class="space-y-3">
			<label class="block space-y-1">
				<span class="text-xs font-medium text-muted-foreground">Server</span>
				<Input bind:value={server} placeholder="https://nd-b.0xf.hu" required />
			</label>
			<label class="block space-y-1">
				<span class="text-xs font-medium text-muted-foreground">Username</span>
				<Input bind:value={username} placeholder="admin" required autocomplete="username" />
			</label>
			<label class="block space-y-1">
				<span class="text-xs font-medium text-muted-foreground">Password</span>
				<Input bind:value={password} type="password" required autocomplete="current-password" />
			</label>
			<label class="inline-flex items-center gap-2 text-xs text-muted-foreground select-none">
				<input type="checkbox" bind:checked={remember} class="accent-primary" />
				<span>Remember password</span>
			</label>
		</div>

		{#if error}
			<div class="rounded bg-destructive/10 border border-destructive/30 px-2.5 py-2 text-xs text-destructive">{error}</div>
		{/if}

		<Button type="submit" variant="default" class="w-full h-9" disabled={busy}>
			{busy ? 'Signing in...' : 'Sign in'}
		</Button>
		{#if isTauriDesktop()}
			<Button type="button" variant="outline" class="w-full h-8 text-xs" onclick={installShortcut}>
				{shortcutMsg || 'Install to Start Menu'}
			</Button>
		{/if}
	</form>
</div>
