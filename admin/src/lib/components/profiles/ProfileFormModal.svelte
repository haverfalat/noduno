<script lang="ts">
	import { untrack } from 'svelte';
	import { profilesApi } from '$api/endpoints';
	import type { AgentProfile } from '$api/types';
	import { inventory } from '$stores/inventory.svelte';
	import Modal from '$components/ui/Modal.svelte';
	import Button from '$components/ui/Button.svelte';
	import Input from '$components/ui/Input.svelte';
	import Select from '$components/ui/Select.svelte';
	import AgentConfigFields from './AgentConfigFields.svelte';
	import { defaultProfileConfig, normalizeAgentConfig, toAgentConfigPayload, type AgentConfigForm } from './agentConfig';

	interface Props {
		open: boolean;
		existing?: AgentProfile | null;
		defaultGroup?: string;
		onclose: () => void;
		onsaved: () => void;
	}

	let { open = $bindable(false), existing = null, defaultGroup = '', onclose, onsaved }: Props = $props();

	let groupName = $state('');
	let name = $state('');
	let description = $state('');
	let note = $state('');
	let config = $state<AgentConfigForm>(defaultProfileConfig());
	let saving = $state(false);
	let error = $state('');

	let wasOpen = false;
	$effect(() => {
		const isOpen = open;
		if (isOpen && !wasOpen) {
			untrack(() => {
				error = '';
				if (existing) {
					groupName = existing.group_name;
					name = existing.name;
					description = existing.description ?? '';
					note = '';
					config = normalizeAgentConfig(existing.settings);
				} else {
					groupName = defaultGroup || inventory.groups[0]?.Name || '';
					name = '';
					description = '';
					note = '';
					config = defaultProfileConfig();
				}
			});
		}
		wasOpen = isOpen;
	});

	async function save() {
		saving = true;
		error = '';
		try {
			const settings = toAgentConfigPayload(config);
			if (existing) {
				await profilesApi.update(existing.id, { name, description, note, settings });
			} else {
				await profilesApi.create(groupName, { name, description, settings });
			}
			onsaved();
			onclose();
		} catch (err) {
			error = err instanceof Error ? err.message : String(err);
		} finally {
			saving = false;
		}
	}
</script>

<Modal
	bind:open
	title={existing ? `Edit Profile: ${existing.name} (v${existing.version})` : 'New Agent Profile'}
	subtitle={existing ? 'Saving creates a new revision. Existing devices stay on their current version until applied.' : 'Preconfigure activity logging and agent settings for a group.'}
	widthClass="max-w-xl"
	{onclose}
>
	<div class="space-y-4">
		<div class="grid grid-cols-2 gap-3">
			<label class="block space-y-1">
				<span class="text-xs font-medium text-muted-foreground">Group</span>
				<Select bind:value={groupName} disabled={!!existing} class="w-full">
					{#each inventory.groups as g}
						<option value={g.Name}>{g.Name}</option>
					{/each}
				</Select>
			</label>
			<label class="block space-y-1">
				<span class="text-xs font-medium text-muted-foreground">Profile Name</span>
				<Input bind:value={name} placeholder="Standard, Full Logging..." required />
			</label>
		</div>

		<label class="block space-y-1">
			<span class="text-xs font-medium text-muted-foreground">Description</span>
			<Input bind:value={description} placeholder="Optional description" />
		</label>

		<AgentConfigFields bind:value={config} title="Activity Logging Features" />

		{#if existing}
			<label class="block space-y-1">
				<span class="text-xs font-medium text-muted-foreground">Revision Note</span>
				<Input bind:value={note} placeholder="What changed in this revision?" />
			</label>
		{/if}

		{#if error}
			<div class="rounded-md bg-destructive/15 px-3 py-2 text-xs text-destructive">{error}</div>
		{/if}
	</div>

	{#snippet footer()}
		<Button variant="ghost" onclick={onclose}>Cancel</Button>
		<Button variant="default" onclick={save} disabled={saving || !name.trim()}>
			{saving ? 'Saving...' : 'Save Profile'}
		</Button>
	{/snippet}
</Modal>
