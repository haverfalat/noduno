<script lang="ts">
	import { Send, Save, Trash2, RefreshCw } from 'lucide-svelte';
	import { api } from '$api/client';
	import { sysMgmtCall } from '$api/session';
	import Button from '$components/ui/Button.svelte';
	import Input from '$components/ui/Input.svelte';
	import Select from '$components/ui/Select.svelte';
	import Switch from '$components/ui/Switch.svelte';

	interface Preset {
		id: number;
		name: string;
		kind: string;
		payload: Record<string, unknown>;
	}

	interface Props {
		deviceId: number;
	}

	let { deviceId }: Props = $props();
	let title = $state('Notice from Administrator');
	let message = $state('');
	let icon = $state('info');
	let buttons = $state('OK');
	let linkText = $state('');
	let linkUrl = $state('');
	let timeoutSec = $state(0);
	let inputPrompt = $state(false);
	let autoOpen = $state(false);

	let presets = $state<Preset[]>([]);
	let presetName = $state('');
	let status = $state('');
	let responseText = $state('');
	let sending = $state(false);

	async function loadPresets() {
		try {
			const all = await api.get<Preset[]>('/presets?kind=popup');
			presets = all ?? [];
		} catch {
			presets = [];
		}
	}

	function applyPreset(p: Preset) {
		const d = p.payload ?? {};
		title = String(d.title ?? '');
		message = String(d.message ?? '');
		icon = String(d.icon ?? 'info');
		buttons = Array.isArray(d.buttons) ? d.buttons.join(', ') : String(d.buttons ?? 'OK');
		linkText = String(d.link_text ?? '');
		linkUrl = String(d.link_url ?? '');
		timeoutSec = Number(d.timeout_sec ?? 0);
		inputPrompt = Boolean(d.input_prompt);
		autoOpen = Boolean(d.auto_open);
	}

	async function savePreset() {
		if (!presetName.trim()) return;
		await api.post('/presets', {
			kind: 'popup',
			name: presetName.trim(),
			payload: {
				title,
				message,
				icon,
				buttons: buttons.split(',').map((s) => s.trim()).filter(Boolean),
				link_text: linkText,
				link_url: linkUrl,
				timeout_sec: Number(timeoutSec),
				input_prompt: inputPrompt,
				auto_open: autoOpen
			}
		});
		presetName = '';
		await loadPresets();
		status = 'Preset saved.';
	}

	async function sendPopup() {
		sending = true;
		status = 'Sending popup...';
		responseText = '';
		try {
			const btnList = buttons.split(',').map((s) => s.trim()).filter(Boolean);
			const resp = await sysMgmtCall<{ popup_res?: { clicked?: string; input?: string; opened_link?: boolean } }>(
				deviceId,
				{
					op: 'ui.popup',
					popup: {
						title,
						message,
						icon,
						buttons: btnList.length ? btnList : ['OK'],
						link_text: linkText.trim() || undefined,
						link_url: linkUrl.trim() || undefined,
						timeout_sec: Number(timeoutSec) || undefined,
						input_prompt: inputPrompt,
						auto_open: autoOpen
					}
				},
				60000
			);
			status = 'Popup completed.';
			if (resp.popup_res) {
				responseText = `Clicked: ${resp.popup_res.clicked || '-'}${resp.popup_res.input ? ` | Reply: ${resp.popup_res.input}` : ''}${resp.popup_res.opened_link ? ' | Opened link' : ''}`;
			}
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		} finally {
			sending = false;
		}
	}

	$effect(() => {
		loadPresets();
	});
</script>

<div class="grid grid-cols-1 xl:grid-cols-[1fr_340px] gap-4">
	<div class="rounded-md border border-border bg-surface p-4 space-y-3.5">
		<h2 class="text-sm font-semibold">Send Interactive Popup</h2>
		<div class="grid grid-cols-1 md:grid-cols-2 gap-3">
			<label class="block space-y-1">
				<span class="text-xs text-muted-foreground">Title</span>
				<Input bind:value={title} />
			</label>
			<label class="block space-y-1">
				<span class="text-xs text-muted-foreground">Icon</span>
				<Select bind:value={icon} class="w-full">
					<option value="info">Info</option>
					<option value="warning">Warning</option>
					<option value="error">Error</option>
					<option value="question">Question</option>
				</Select>
			</label>
		</div>

		<label class="block space-y-1">
			<span class="text-xs text-muted-foreground">Message</span>
			<textarea
				bind:value={message}
				rows="4"
				placeholder="Enter message to display on the remote desktop..."
				class="w-full rounded-md border border-border bg-muted p-2.5 text-sm text-foreground focus:outline-none focus:ring-2 focus:ring-ring/50"
			></textarea>
		</label>

		<div class="grid grid-cols-1 md:grid-cols-2 gap-3">
			<label class="block space-y-1">
				<span class="text-xs text-muted-foreground">Buttons (comma-separated)</span>
				<Input bind:value={buttons} placeholder="OK, Cancel" />
			</label>
			<label class="block space-y-1">
				<span class="text-xs text-muted-foreground">Auto-close Timeout (seconds, 0 = none)</span>
				<Input type="number" bind:value={timeoutSec} min={0} />
			</label>
			<label class="block space-y-1">
				<span class="text-xs text-muted-foreground">Link Text (optional)</span>
				<Input bind:value={linkText} placeholder="Open Portal" />
			</label>
			<label class="block space-y-1">
				<span class="text-xs text-muted-foreground">Link URL (optional)</span>
				<Input bind:value={linkUrl} placeholder="https://..." />
			</label>
		</div>

		<div class="flex flex-wrap items-center gap-4">
			<Switch bind:checked={inputPrompt} label="Ask user for text reply" />
			<Switch bind:checked={autoOpen} label="Auto-open link URL" />
		</div>

		<div class="flex flex-wrap items-center gap-2 pt-1">
			<Button variant="default" onclick={sendPopup} disabled={sending || !message.trim()}>
				<Send class="h-3.5 w-3.5" /> {sending ? 'Waiting for user...' : 'Send Popup'}
			</Button>
			{#if status}<span class="text-xs text-muted-foreground">{status}</span>{/if}
		</div>
		{#if responseText}
			<div class="rounded-md bg-success/15 px-3 py-2 text-xs text-success">{responseText}</div>
		{/if}
	</div>

	<div class="space-y-4">
		<div class="rounded-md border border-border bg-surface p-4 space-y-2">
			<div class="text-xs font-semibold text-muted-foreground uppercase">Live Preview</div>
			<div class="rounded-md border border-border bg-background p-3 space-y-2">
				<div class="text-xs font-semibold">[{icon.toUpperCase()}] {title || 'Untitled'}</div>
				<div class="text-xs text-muted-foreground whitespace-pre-wrap">{message || 'Message body...'}</div>
				{#if linkUrl}
					<div class="text-xs text-primary underline">{linkText || linkUrl}</div>
				{/if}
				{#if inputPrompt}
					<div class="h-7 rounded border border-border bg-muted px-2 flex items-center text-[11px] text-muted-foreground">User reply input...</div>
				{/if}
				<div class="flex flex-wrap justify-end gap-1.5 pt-1">
					{#each buttons.split(',').map((s) => s.trim()).filter(Boolean) as b}
						<span class="rounded bg-surface-alt px-2 py-1 text-[11px] border border-border">{b}</span>
					{/each}
				</div>
			</div>
		</div>

		<div class="rounded-md border border-border bg-surface p-4 space-y-2.5">
			<div class="flex items-center justify-between">
				<span class="text-xs font-semibold">Saved Presets</span>
				<Button size="sm" variant="ghost" onclick={loadPresets}><RefreshCw class="h-3.5 w-3.5" /></Button>
			</div>
			<div class="flex items-center gap-1.5">
				<Input bind:value={presetName} placeholder="Preset name..." />
				<Button size="sm" variant="secondary" onclick={savePreset} disabled={!presetName.trim()}><Save class="h-3.5 w-3.5" /></Button>
			</div>
			<div class="space-y-1">
				{#each presets as p (p.id)}
					<div class="flex items-center justify-between gap-1 rounded px-2 py-1 hover:bg-surface-alt/50 text-xs">
						<button type="button" onclick={() => applyPreset(p)} class="truncate text-left flex-1 cursor-pointer hover:text-primary">{p.name}</button>
						<Button size="sm" variant="ghost" class="text-destructive" onclick={async () => { await api.del(`/presets/${p.id}`); await loadPresets(); }}>
							<Trash2 class="h-3 w-3" />
						</Button>
					</div>
				{:else}
					<div class="text-xs text-muted-foreground">No saved popup presets.</div>
				{/each}
			</div>
		</div>
	</div>
</div>
