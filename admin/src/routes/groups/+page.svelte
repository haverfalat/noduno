<script lang="ts">
	import { goto } from '$app/navigation';
	import { base } from '$app/paths';
	import { FolderPlus, Download, KeyRound, SlidersHorizontal, Eye, ShieldAlert, Cast } from 'lucide-svelte';
	import { inventory } from '$stores/inventory.svelte';
	import { auth } from '$stores/auth.svelte';
	import { devicesApi } from '$api/endpoints';
	import Button from '$components/ui/Button.svelte';
	import Input from '$components/ui/Input.svelte';
	import Modal from '$components/ui/Modal.svelte';
	import CopyField from '$components/common/CopyField.svelte';
	import InstallerModal from '$components/profiles/InstallerModal.svelte';
	import ProfileFormModal from '$components/profiles/ProfileFormModal.svelte';
	import LockModal from '$components/bulk/LockModal.svelte';
	import DemoCastModal from '$components/bulk/DemoCastModal.svelte';

	let lockOpen = $state(false);
	let castOpen = $state(false);

	let createOpen = $state(false);
	let newGroupName = $state('');
	let creating = $state(false);
	let createError = $state('');

	let promptProfileGroup = $state('');
	let profileModalOpen = $state(false);
	let profileModalGroup = $state('');

	let installerOpen = $state(false);
	let installerGroup = $state('');

	let inviteOpen = $state(false);
	let inviteGroup = $state('');
	let inviteToken = $state('');

	function groupCounts(name: string) {
		const devs = inventory.devices.filter((d) => d.Group === name);
		return { online: devs.filter((d) => d.Online).length, total: devs.length };
	}

	async function createGroup() {
		creating = true;
		createError = '';
		try {
			const g = newGroupName.trim();
			await devicesApi.createGroup(g);
			await inventory.refresh();
			createOpen = false;
			newGroupName = '';
			promptProfileGroup = g;
		} catch (err) {
			createError = err instanceof Error ? err.message : String(err);
		} finally {
			creating = false;
		}
	}

	async function openInvite(group: string) {
		inviteGroup = group;
		inviteToken = await devicesApi.createInvite(group);
		inviteOpen = true;
	}
</script>

<div class="flex flex-col h-full">
	<div class="page-toolbar shrink-0 md:h-11 border-b border-border bg-surface px-4 flex items-center justify-between gap-2">
		<div class="flex items-center gap-2">
			<h1 class="text-sm font-semibold text-foreground">Groups</h1>
			<Button size="sm" variant="secondary" onclick={() => (lockOpen = true)} disabled={inventory.devices.length === 0}>
				<ShieldAlert class="h-3.5 w-3.5" /> Device Restrictions...
			</Button>
			<Button size="sm" variant="secondary" onclick={() => (castOpen = true)} disabled={inventory.devices.length === 0}>
				<Cast class="h-3.5 w-3.5" /> Cast Screen...
			</Button>
		</div>
		{#if auth.admin}
			<Button variant="default" onclick={() => (createOpen = true)}>
				<FolderPlus class="h-3.5 w-3.5" /> New Group
			</Button>
		{/if}
	</div>

	<div class="flex-1 overflow-y-auto">
		<table class="w-full text-xs border-collapse">
			<thead class="sticky top-0 z-10 bg-surface-alt text-muted-foreground border-b border-border">
					<tr>
						<th class="text-left px-3 py-2 font-medium">Group</th>
						<th class="text-left px-3 py-2 font-medium">Access</th>
						<th class="text-left px-3 py-2 font-medium">Online / Total</th>
						<th class="text-right px-3 py-2 font-medium">Actions</th>
					</tr>
				</thead>
				<tbody class="divide-y divide-border/50">
					{#each inventory.groups as g}
						{@const c = groupCounts(g.Name)}
						<tr class="hover:bg-surface-alt/40">
							<td class="px-3 py-2 font-semibold text-foreground">{g.Name}</td>
							<td class="px-3 py-2 text-muted-foreground">{auth.admin ? 'Administrator' : g.Manage ? 'Operator' : 'Viewer'}</td>
							<td class="px-3 py-2 text-muted-foreground">{c.online} / {c.total}</td>
							<td class="px-3 py-2">
								<div class="flex items-center justify-end gap-1.5">
									<Button size="sm" variant="ghost" onclick={() => goto(`${base}/devices`)}>
										<Eye class="h-3.5 w-3.5" /> Devices
									</Button>
									{#if g.Manage || auth.admin}
										<Button size="sm" variant="secondary" onclick={() => goto(`${base}/profiles`)}>
											<SlidersHorizontal class="h-3.5 w-3.5" /> Profiles
										</Button>
										<Button size="sm" variant="secondary" onclick={() => openInvite(g.Name)}>
											<KeyRound class="h-3.5 w-3.5" /> Enroll
										</Button>
										<Button size="sm" variant="default" onclick={() => { installerGroup = g.Name; installerOpen = true; }}>
											<Download class="h-3.5 w-3.5" /> Installer
										</Button>
									{/if}
								</div>
							</td>
						</tr>
					{:else}
						<tr><td colspan="4" class="px-3 py-10 text-center text-muted-foreground">No groups yet. Click New Group to get started.</td></tr>
					{/each}
			</tbody>
		</table>
	</div>
</div>

<Modal bind:open={createOpen} title="New Group" widthClass="max-w-md" onclose={() => (createOpen = false)}>
	<div class="space-y-3">
		<label class="block space-y-1">
			<span class="text-xs font-medium text-muted-foreground">Group Name</span>
			<Input bind:value={newGroupName} placeholder="e.g. Lab, Office, Engineering" />
		</label>
		{#if createError}
			<div class="rounded-md bg-destructive/15 px-3 py-2 text-xs text-destructive">{createError}</div>
		{/if}
	</div>
	{#snippet footer()}
		<Button variant="ghost" onclick={() => (createOpen = false)}>Cancel</Button>
		<Button variant="default" onclick={createGroup} disabled={creating || !newGroupName.trim()}>Create</Button>
	{/snippet}
</Modal>

<Modal
	open={promptProfileGroup !== ''}
	title={`Group Created: ${promptProfileGroup}`}
	widthClass="max-w-md"
	onclose={() => (promptProfileGroup = '')}
>
	<p class="text-xs text-muted-foreground">
		Next step: create an Agent Profile for <strong class="text-foreground">{promptProfileGroup}</strong> to configure activity logging (Applications, Disk Activity, Screenshots) and download preconfigured installers.
	</p>
	{#snippet footer()}
		<Button variant="ghost" onclick={() => (promptProfileGroup = '')}>Later</Button>
		<Button
			variant="default"
			onclick={() => {
				profileModalGroup = promptProfileGroup;
				promptProfileGroup = '';
				profileModalOpen = true;
			}}
		>
			Create Agent Profile
		</Button>
	{/snippet}
</Modal>

<ProfileFormModal
	bind:open={profileModalOpen}
	defaultGroup={profileModalGroup}
	onclose={() => (profileModalOpen = false)}
	onsaved={() => goto(`${base}/profiles`)}
/>

<InstallerModal
	bind:open={installerOpen}
	group={installerGroup}
	onclose={() => (installerOpen = false)}
	onCreateProfile={(g) => {
		installerOpen = false;
		profileModalGroup = g;
		profileModalOpen = true;
	}}
/>

<Modal bind:open={inviteOpen} title={`Enroll Device: ${inviteGroup}`} widthClass="max-w-lg" onclose={() => (inviteOpen = false)}>
	<div class="space-y-3">
		<CopyField label="Single-use enrollment token (valid 10 min)" value={inviteToken} />
	</div>
	{#snippet footer()}
		<Button variant="default" onclick={() => (inviteOpen = false)}>Done</Button>
	{/snippet}
</Modal>

<LockModal bind:open={lockOpen} targets={inventory.devices} onclose={() => (lockOpen = false)} />
<DemoCastModal bind:open={castOpen} targets={inventory.devices} onclose={() => (castOpen = false)} />
