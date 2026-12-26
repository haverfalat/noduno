<script lang="ts">
	import { Plus, Check } from 'lucide-svelte';
	import { api } from '$api/client';
	import Button from '$components/ui/Button.svelte';
	import Input from '$components/ui/Input.svelte';
	import Select from '$components/ui/Select.svelte';
	import Modal from '$components/ui/Modal.svelte';
	import ScopePicker from './ScopePicker.svelte';
	import { formatScope, type AccountGroup, type IAMAccount, type IAMRole } from './types';

	interface Props {
		open: boolean;
		group: AccountGroup | null;
		allGroups: AccountGroup[];
		accounts: IAMAccount[];
		roles: IAMRole[];
		onclose: () => void;
		onchanged: () => void;
	}

	let { open = $bindable(false), group, allGroups, accounts, roles, onclose, onchanged }: Props = $props();

	let tab = $state<'members' | 'roles' | 'settings'>('members');
	let name = $state('');
	let description = $state('');
	let parentId = $state('');
	let members = $state<string[]>([]);
	let roleId = $state(0);
	let scopeType = $state('global');
	let scopeId = $state('');
	let status = $state('');

	$effect(() => {
		if (open) {
			tab = group ? 'members' : 'settings';
			name = group?.name ?? '';
			description = group?.description ?? '';
			parentId = group?.parent_id ? String(group.parent_id) : '';
			members = [...(group?.members ?? [])];
			roleId = roles[0]?.id ?? 0;
			scopeType = 'global';
			scopeId = '';
			status = '';
		}
	});

	async function saveDetails() {
		if (!name.trim()) return;
		const payload: Record<string, unknown> = {
			name: name.trim(),
			description: description.trim()
		};
		if (group) payload.id = group.id;
		if (parentId) payload.parent_id = Number(parentId);
		try {
			await api.post('/iam/groups', payload);
			status = group ? 'Group saved.' : 'Group created.';
			onchanged();
			if (!group) onclose();
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		}
	}

	async function toggleMember(username: string, on: boolean) {
		if (!group) return;
		try {
			if (on) {
				await api.post(`/iam/groups/${group.id}/members`, { Username: username });
				members = [...members, username];
			} else {
				await api.del(`/iam/groups/${group.id}/members/${encodeURIComponent(username)}`);
				members = members.filter((m) => m !== username);
			}
			onchanged();
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		}
	}

	async function assignGroupRole() {
		if (!group || !roleId) return;
		try {
			await api.post(`/iam/groups/${group.id}/roles`, {
				role_id: Number(roleId),
				scope_type: scopeType,
				scope_id: scopeId
			});
			status = 'Role assigned to group.';
			onchanged();
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		}
	}
</script>

<Modal bind:open title={group ? `Account Group: ${group.name}` : 'New Account Group'} widthClass="max-w-xl" {onclose}>
	<div class="space-y-3">
		{#if group}
			<div class="flex items-center justify-between gap-2 border-b border-border pb-2">
				<div class="flex items-center gap-1">
					<Button size="sm" variant={tab === 'members' ? 'default' : 'ghost'} onclick={() => (tab = 'members')}>Members ({members.length})</Button>
					<Button size="sm" variant={tab === 'roles' ? 'default' : 'ghost'} onclick={() => (tab = 'roles')}>Group Roles</Button>
					<Button size="sm" variant={tab === 'settings' ? 'default' : 'ghost'} onclick={() => (tab = 'settings')}>Settings</Button>
				</div>
				{#if status}<span class="text-xs text-muted-foreground">{status}</span>{/if}
			</div>
		{:else if status}
			<div class="text-xs text-destructive">{status}</div>
		{/if}

		{#if group && tab === 'members'}
			<div class="max-h-64 overflow-y-auto rounded-[4px] border border-border divide-y divide-border/40">
				{#each accounts as a (a.username)}
					<label class="flex items-center justify-between px-3 py-1.5 text-xs hover:bg-surface-alt/40">
						<span class="inline-flex items-center gap-2">
							<input
								type="checkbox"
								checked={members.includes(a.username)}
								onchange={(e) => toggleMember(a.username, (e.currentTarget as HTMLInputElement).checked)}
							/>
							<span class="font-medium">{a.username}</span>
						</span>
						<span class="text-muted-foreground">{a.display_name || (a.admin ? 'Administrator' : 'Member')}</span>
					</label>
				{/each}
			</div>
		{:else if group && tab === 'roles'}
			<div class="space-y-3">
				<div class="text-xs text-muted-foreground">
					Assigned roles:
					{#if group.roles?.length}
						<span class="text-foreground">
							{group.roles.map((r) => `${r.role_name} (${formatScope(r.scope_type, r.scope_id)})`).join(', ')}
						</span>
					{:else}
						<span>none</span>
					{/if}
				</div>
				<div class="space-y-2 rounded-[4px] border border-border bg-surface-alt/25 p-3">
					<Select bind:value={roleId} class="w-full">
						{#each roles as r (r.id)}<option value={r.id}>{r.name}</option>{/each}
					</Select>
					<ScopePicker bind:scopeType bind:scopeId allowDevice={false} />
					<Button size="sm" variant="default" onclick={assignGroupRole}><Plus class="h-3.5 w-3.5" /> Assign Role</Button>
				</div>
			</div>
		{:else}
			<div class="space-y-2.5 text-xs">
				<label class="block space-y-1">
					<span class="text-muted-foreground">Group Name</span>
					<Input bind:value={name} placeholder="e.g. Support Team" />
				</label>
				<label class="block space-y-1">
					<span class="text-muted-foreground">Description</span>
					<Input bind:value={description} placeholder="Optional description" />
				</label>
				<label class="block space-y-1">
					<span class="text-muted-foreground">Parent Group (optional)</span>
					<Select bind:value={parentId} class="w-full">
						<option value="">None (top level)</option>
						{#each allGroups.filter((g) => !group || g.id !== group.id) as og (og.id)}
							<option value={String(og.id)}>{og.name}</option>
						{/each}
					</Select>
				</label>
				<Button size="sm" variant="default" onclick={saveDetails} disabled={!name.trim()}>
					<Check class="h-3.5 w-3.5" /> {group ? 'Save Details' : 'Create Group'}
				</Button>
			</div>
		{/if}
	</div>
	{#snippet footer()}
		<Button variant="secondary" onclick={onclose}>Close</Button>
	{/snippet}
</Modal>
