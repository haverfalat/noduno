<script lang="ts">
	import { trackBatch } from '$stores/bgTasks.svelte';
	import { untrack } from 'svelte';
	import { Globe, Save, Trash2, ExternalLink } from 'lucide-svelte';
	import { presetsApi } from '$api/endpoints';
	import { sysMgmtCall } from '$api/session';
	import type { Device, UserPreset } from '$api/types';
	import Button from '$components/ui/Button.svelte';
	import Input from '$components/ui/Input.svelte';
	import Modal from '$components/ui/Modal.svelte';

	interface Props {
		open: boolean;
		targets: Device[];
		onclose: () => void;
	}

	let { open = $bindable(), targets, onclose }: Props = $props();

	let presets = $state<UserPreset[]>([]);
	let selectedId = $state<number | null>(null);
	let name = $state('');
	let url = $state('https://');
	let autoOpen = $state(true);
	let status = $state('');
	let busy = $state(false);

	const onlineTargets = $derived(targets.filter((d) => d.Online));

	async function loadPresets() {
		try {
			presets = (await presetsApi.list('website')) ?? [];
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		}
	}

	function selectPreset(p: UserPreset) {
		selectedId = p.ID;
		name = p.Name;
		try {
			url = JSON.parse(p.Payload) as string;
		} catch {
			url = p.Payload;
		}
	}

	async function savePreset() {
		if (!name.trim() || !url.trim()) return;
		try {
			await presetsApi.create({ Kind: 'website', Name: name.trim(), Payload: JSON.stringify(url.trim()) });
			status = `Saved preset: ${name.trim()}`;
			await loadPresets();
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		}
	}

	async function deletePreset() {
		if (!selectedId) return;
		await presetsApi.remove(selectedId);
		selectedId = null;
		status = 'Removed preset.';
		await loadPresets();
	}

	async function openOnTargets() {
		const targetUrl = url.trim();
		if (!targetUrl || onlineTargets.length === 0) return;
		busy = true;
		status = `Sending URL to ${onlineTargets.length} device(s)...`;
		let ok = 0;
		await trackBatch('Opening websites',
			onlineTargets.map(async (d) => {
				try {
					await sysMgmtCall(d.ID, {
						op: 'ui.popup',
						popup: {
							title: name.trim() || 'Open Website',
							message: `Open ${targetUrl}?`,
							icon: 'info',
							link_url: targetUrl,
							auto_open: autoOpen,
							buttons: ['Open', 'Dismiss']
						}
					});
					ok++;
				} catch {
					// skip
				}
			})
		);
		busy = false;
		status = `Sent website to ${ok} / ${onlineTargets.length} online device(s).`;
	}

	let wasOpen = false;
	$effect(() => {
		const isOpen = open;
		if (isOpen && !wasOpen) {
			wasOpen = true;
			untrack(() => void loadPresets());
		} else if (!isOpen) {
			wasOpen = false;
		}
	});
</script>

<Modal bind:open title={`Open Website (${onlineTargets.length} online target${onlineTargets.length === 1 ? '' : 's'})`} widthClass="max-w-2xl" {onclose}>
	<div class="grid grid-cols-1 md:grid-cols-3 gap-4 text-xs">
		<div class="border border-border rounded-md p-2 flex flex-col max-h-64">
			<div class="flex items-center justify-between mb-2">
				<span class="font-semibold">Saved Presets</span>
				<Button size="sm" variant="destructive" onclick={deletePreset} disabled={!selectedId}>
					<Trash2 class="h-3.5 w-3.5" />
				</Button>
			</div>
			<div class="flex-1 overflow-y-auto space-y-1">
				{#each presets as p (p.ID)}
					<button
						type="button"
						onclick={() => selectPreset(p)}
						class={`w-full text-left px-2 py-1.5 rounded truncate ${selectedId === p.ID ? 'bg-primary/20 font-medium text-foreground' : 'hover:bg-surface-alt text-muted-foreground'}`}
					>
						{p.Name}
					</button>
				{:else}
					<div class="text-muted-foreground px-2 py-4">No website presets yet.</div>
				{/each}
			</div>
		</div>

		<div class="md:col-span-2 space-y-3">
			<label class="block space-y-1">
				<span class="text-muted-foreground">Preset Name</span>
				<Input bind:value={name} placeholder="e.g. Company Portal" />
			</label>
			<label class="block space-y-1">
				<span class="text-muted-foreground">URL</span>
				<Input bind:value={url} placeholder="https://example.com" />
			</label>
			<label class="inline-flex items-center gap-2 cursor-pointer">
				<input type="checkbox" bind:checked={autoOpen} class="accent-primary" />
				<span>Open immediately on target (skip user prompt)</span>
			</label>
			{#if status}
				<div class="rounded border border-border bg-surface-alt/50 px-2.5 py-1.5 text-muted-foreground">{status}</div>
			{/if}
		</div>
	</div>

	{#snippet footer()}
		<Button variant="secondary" onclick={savePreset} disabled={!name.trim() || !url.trim()}>
			<Save class="h-3.5 w-3.5" /> Save Preset
		</Button>
		<Button variant="ghost" onclick={onclose}>Close</Button>
		<Button variant="default" onclick={openOnTargets} disabled={busy || onlineTargets.length === 0 || !url.trim()}>
			<ExternalLink class="h-3.5 w-3.5" /> <Globe class="h-3.5 w-3.5" /> Open on Targets
		</Button>
	{/snippet}
</Modal>
