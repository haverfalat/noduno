<script lang="ts">
	import { Download, Upload, Trash2, Copy } from 'lucide-svelte';
	import { sysMgmtCall } from '$api/session';
	import Button from '$components/ui/Button.svelte';
	import { formatBytes } from '$utils/format';

	interface Props {
		deviceId: number;
	}

	let { deviceId }: Props = $props();
	let text = $state('');
	let status = $state('');
	let busy = $state(false);

	async function fetchClip() {
		busy = true;
		status = 'Reading remote clipboard...';
		try {
			const resp = await sysMgmtCall<{ clipboard?: { text?: string; available: boolean; truncated?: boolean }; clip_text?: string }>(deviceId, { op: 'clip.get' });
			if (resp.clipboard?.available === false) throw new Error('Remote clipboard unavailable');
			text = resp.clipboard?.text ?? resp.clip_text ?? '';
			status = `Fetched ${formatBytes(new TextEncoder().encode(text).length)} from remote clipboard.`;
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		} finally {
			busy = false;
		}
	}

	async function pushClip() {
		busy = true;
		status = 'Writing remote clipboard...';
		try {
			await sysMgmtCall(deviceId, { op: 'clip.set', clip_text: text });
			status = 'Updated remote clipboard.';
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		} finally {
			busy = false;
		}
	}

	async function clearClip() {
		busy = true;
		try {
			await sysMgmtCall(deviceId, { op: 'clip.clear' });
			text = '';
			status = 'Cleared remote clipboard.';
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		} finally {
			busy = false;
		}
	}

	async function copyLocal() {
		try {
			await navigator.clipboard.writeText(text);
			status = 'Copied to local clipboard.';
		} catch { status = 'Select the text and copy it using your browser.'; }
	}
</script>

<div class="rounded-md border border-border bg-surface p-4 space-y-3 max-w-3xl">
	<div class="flex items-center justify-between">
		<h2 class="text-sm font-semibold">Remote Clipboard</h2>
		<span class="text-xs text-muted-foreground">{formatBytes(new TextEncoder().encode(text).length)}</span>
	</div>
	<textarea
		bind:value={text}
		rows="10"
		placeholder="Click Get Remote Clipboard to read, or type text and click Set Remote Clipboard..."
		class="w-full rounded-md border border-border bg-muted p-3 text-xs font-mono text-foreground focus:outline-none focus:ring-2 focus:ring-ring/50"
	></textarea>
	<div class="flex flex-wrap items-center gap-2">
		<Button variant="secondary" onclick={fetchClip} disabled={busy}><Download class="h-3.5 w-3.5" /> Get Remote Clipboard</Button>
		<Button variant="default" onclick={pushClip} disabled={busy}><Upload class="h-3.5 w-3.5" /> Set Remote Clipboard</Button>
		<Button variant="outline" onclick={copyLocal} disabled={!text}><Copy class="h-3.5 w-3.5" /> Copy Locally</Button>
		<Button variant="destructive" onclick={clearClip} disabled={busy}><Trash2 class="h-3.5 w-3.5" /> Clear Remote</Button>
	</div>
	{#if status}<div class="text-xs text-muted-foreground">{status}</div>{/if}
</div>
