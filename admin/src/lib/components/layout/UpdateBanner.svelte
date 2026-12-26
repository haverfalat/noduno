<script lang="ts">
	import { Download } from 'lucide-svelte';
	import { auth } from '$stores/auth.svelte';
	import { apiUrl } from '$api/client';
	import { isTauriDesktop } from '$utils/windows';
	import Button from '$components/ui/Button.svelte';

	interface UpdateManifest {
		Version?: string;
		SHA256?: string;
		Path?: string;
	}

	let available = $state<{ version: string; sha256: string; path: string } | null>(null);
	let busy = $state(false);
	let status = $state('');

	function tauriInvoke<T>(cmd: string, args?: Record<string, unknown>): Promise<T> | null {
		if (typeof window === 'undefined') return null;
		const inv = (window as unknown as { __TAURI_INTERNALS__?: { invoke?: (c: string, a?: unknown) => Promise<T> } })
			.__TAURI_INTERNALS__?.invoke;
		return inv ? inv(cmd, args) : null;
	}

	function isNewer(remote: string, current: string): boolean {
		const parse = (v: string) => v.replace(/^v/i, '').split(/[.+-]/).slice(0, 3).map((n) => Number(n) || 0);
		const r = parse(remote);
		const c = parse(current);
		for (let i = 0; i < 3; i++) {
			if (r[i] > c[i]) return true;
			if (r[i] < c[i]) return false;
		}
		return false;
	}

	async function checkUpdate() {
		if (!isTauriDesktop() || !auth.authenticated) return;
		try {
			const info = await tauriInvoke<{ version: string; os: string; arch: string }>('app_platform_info');
			if (!info) return;
			const res = await fetch(apiUrl(`/admin/update/${info.os}/${info.arch}`));
			if (!res.ok) return;
			const m = (await res.json()) as UpdateManifest;
			if (m.Version && m.Path && isNewer(m.Version, info.version)) {
				available = { version: m.Version, sha256: (m.SHA256 ?? '').toLowerCase(), path: m.Path };
			}
		} catch {
			// silent check failure
		}
	}

	async function installUpdate() {
		if (!available) return;
		busy = true;
		status = `Downloading v${available.version}...`;
		try {
			const res = await fetch(apiUrl(available.path));
			if (!res.ok) throw new Error(`HTTP ${res.status}`);
			const buf = await res.arrayBuffer();
			if (available.sha256) {
				const digest = await crypto.subtle.digest('SHA-256', buf);
				const hex = Array.from(new Uint8Array(digest)).map((b) => b.toString(16).padStart(2, '0')).join('');
				if (hex !== available.sha256) throw new Error('Update checksum mismatch');
			}
			status = 'Installing update and restarting...';
			await tauriInvoke('apply_admin_update', { data: Array.from(new Uint8Array(buf)) });
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
			busy = false;
		}
	}

	$effect(() => {
		if (auth.authenticated && isTauriDesktop()) {
			void checkUpdate();
		}
	});
</script>

{#if available}
	<div class="shrink-0 border-b border-primary/40 bg-primary/10 px-3.5 py-1.5 flex items-center justify-between gap-3 text-xs">
		<span class="truncate">
			Update available: <strong>v{available.version}</strong>
			{#if status}<span class="text-muted-foreground ml-2">{status}</span>{/if}
		</span>
		<div class="flex items-center gap-1.5 shrink-0">
			<Button size="sm" variant="default" disabled={busy} onclick={installUpdate}>
				<Download class="h-3.5 w-3.5" /> {busy ? 'Updating...' : 'Update & Restart'}
			</Button>
			{#if !busy}
				<Button size="sm" variant="ghost" onclick={() => (available = null)}>Later</Button>
			{/if}
		</div>
	</div>
{/if}
