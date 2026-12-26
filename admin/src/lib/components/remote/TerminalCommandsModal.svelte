<script lang="ts">
	import { untrack } from 'svelte';
	import { Play, Save, Trash2 } from 'lucide-svelte';
	import { presetsApi } from '$api/endpoints';
	import type { UserPreset } from '$api/types';
	import Button from '$components/ui/Button.svelte';
	import Input from '$components/ui/Input.svelte';
	import Modal from '$components/ui/Modal.svelte';

	interface Props {
		open: boolean;
		host: string;
		connected: boolean;
		onRun: (script: string) => void;
		onclose: () => void;
	}

	let { open = $bindable(), host, connected, onRun, onclose }: Props = $props();
	let presets = $state<UserPreset[]>([]);
	let selectedId = $state<number | null>(null);
	let name = $state('');
	let cmd = $state('');
	let status = $state('Saved per account');

	async function load() {
		try {
			presets = (await presetsApi.list('command')) ?? [];
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		}
	}

	function select(p: UserPreset) {
		selectedId = p.ID;
		name = p.Name;
		try {
			const parsed = JSON.parse(p.Payload) as { Command?: string; command?: string };
			cmd = parsed.Command ?? parsed.command ?? '';
		} catch {
			cmd = p.Payload;
		}
	}

	async function save() {
		if (!name.trim() || !cmd.trim()) return;
		try {
			const saved = await presetsApi.create({ Kind: 'command', Name: name.trim(), Payload: JSON.stringify({ Command: cmd }) });
			status = `Saved command: ${saved.Name}`;
			await load();
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		}
	}

	async function remove() {
		if (!selectedId) return;
		await presetsApi.remove(selectedId);
		selectedId = null;
		status = 'Deleted';
		await load();
	}

	let wasOpen = false;
	$effect(() => {
		const isOpen = open;
		if (isOpen && !wasOpen) { wasOpen = true; untrack(() => void load()); }
		else if (!isOpen) wasOpen = false;
	});
</script>

<Modal bind:open title={`Saved Commands: ${host}`} widthClass="max-w-3xl" {onclose}>
	<div class="grid grid-cols-1 md:grid-cols-3 gap-4 min-h-72">
		<div class="border border-border rounded p-2 flex flex-col">
			<div class="flex items-center justify-between mb-2">
				<span class="text-xs font-semibold">Saved Commands</span>
				<Button size="sm" variant="destructive" onclick={remove} disabled={!selectedId}><Trash2 class="h-3.5 w-3.5" /></Button>
			</div>
			<div class="flex-1 overflow-y-auto space-y-0.5">
				{#each presets as p (p.ID)}
					<button
						type="button"
						onclick={() => select(p)}
						class={`w-full text-left px-2 py-1.5 rounded text-xs truncate ${selectedId === p.ID ? 'bg-surface-alt text-foreground font-medium' : 'hover:bg-surface-alt/60 text-muted-foreground'}`}
					>
						{p.Name}
					</button>
				{:else}
					<div class="text-xs text-muted-foreground px-2 py-4">No saved commands yet.</div>
				{/each}
			</div>
		</div>

		<div class="md:col-span-2 flex flex-col gap-2">
			<Input bind:value={name} placeholder="Command preset name" />
			<textarea
				bind:value={cmd}
				rows="9"
				placeholder="Enter single or multiline shell script/commands..."
				class="w-full flex-1 rounded border border-border bg-background p-2.5 text-xs font-mono text-foreground focus:outline-none focus:ring-1 focus:ring-ring"
			></textarea>
			<div class="flex items-center justify-between gap-2">
				<Button size="sm" variant="secondary" onclick={save}><Save class="h-3.5 w-3.5" /> Save</Button>
				<span class="text-xs text-muted-foreground truncate">{status}</span>
				<Button
					size="sm"
					variant="default"
					disabled={!connected || !cmd.trim()}
					onclick={() => { onRun(cmd); status = 'Sent to active terminal'; }}
				>
					<Play class="h-3.5 w-3.5" /> Run in Terminal
				</Button>
			</div>
		</div>
	</div>
</Modal>
