<script lang="ts">
	import { RefreshCw, UserPlus, ShieldCheck, Trash2, Plus, Pencil, Eye } from 'lucide-svelte';
	import { api } from '$api/client';
	import { opsApi } from '$api/endpoints';
	import { inventory } from '$stores/inventory.svelte';
	import { confirmDialog } from '$stores/dialog.svelte';
	import Button from '$components/ui/Button.svelte';
	import Input from '$components/ui/Input.svelte';
	import Select from '$components/ui/Select.svelte';
	import Modal from '$components/ui/Modal.svelte';
	import PermissionPicker from '$components/iam/PermissionPicker.svelte';
	import ScopePicker from '$components/iam/ScopePicker.svelte';
	import AccountEditorModal from '$components/iam/AccountEditorModal.svelte';
	import GroupEditorModal from '$components/iam/GroupEditorModal.svelte';
	import PolicyEditorModal from '$components/iam/PolicyEditorModal.svelte';
	import {
		formatScope,
		type AccountGroup,
		type EffectiveDecision,
		type IAMAccount,
		type IAMPolicy,
		type IAMRole,
		type PermissionDef
	} from '$components/iam/types';

	let tab = $state<'accounts' | 'groups' | 'roles' | 'policies' | 'simulator'>('accounts');
	let catalog = $state<PermissionDef[]>([]);
	let accounts = $state<IAMAccount[]>([]);
	let groups = $state<AccountGroup[]>([]);
	let roles = $state<IAMRole[]>([]);
	let policies = $state<IAMPolicy[]>([]);
	let search = $state('');
	let status = $state('');
	let selectedUsers = $state<string[]>([]);

	let userModal = $state(false);
	let newUsername = $state('');
	let newPassword = $state('');

	let editingAccount = $state<IAMAccount | null>(null);
	let accountModalOpen = $state(false);

	let editingGroup = $state<AccountGroup | null>(null);
	let groupModalOpen = $state(false);

	let roleModal = $state(false);
	let editingRoleId = $state<number | null>(null);
	let roleReadonly = $state(false);
	let roleName = $state('');
	let roleDesc = $state('');
	let rolePerms = $state<string[]>([]);

	let editingPolicy = $state<IAMPolicy | null>(null);
	let policyModalOpen = $state(false);

	let simUser = $state('');
	let simPerm = $state('devices.view');
	let simScopeType = $state('global');
	let simScopeId = $state('');
	let simDecision = $state<EffectiveDecision | null>(null);

	const q = $derived(search.trim().toLowerCase());
	const filteredAccounts = $derived(q ? accounts.filter((a) => `${a.username} ${a.display_name ?? ''} ${a.status}`.toLowerCase().includes(q)) : accounts);
	const filteredGroups = $derived(q ? groups.filter((g) => `${g.name} ${g.description ?? ''} ${g.parent_name ?? ''}`.toLowerCase().includes(q)) : groups);
	const filteredRoles = $derived(q ? roles.filter((r) => `${r.name} ${r.description ?? ''}`.toLowerCase().includes(q)) : roles);
	const filteredPolicies = $derived(q ? policies.filter((p) => `${p.name} ${p.effect} ${p.scope_type}`.toLowerCase().includes(q)) : policies);

	async function load() {
		const [c, a, g, r, p] = await Promise.all([
			opsApi.iamPermissions(),
			opsApi.iamAccounts(),
			opsApi.iamGroups(),
			opsApi.iamRoles(),
			opsApi.iamPolicies()
		]);
		catalog = c ?? [];
		accounts = (a as IAMAccount[]) ?? [];
		groups = (g as AccountGroup[]) ?? [];
		roles = (r as IAMRole[]) ?? [];
		policies = (p as IAMPolicy[]) ?? [];
		if (!simUser && accounts.length > 0) simUser = accounts[0].username;
		if (editingAccount) editingAccount = accounts.find((x) => x.username === editingAccount?.username) ?? editingAccount;
		if (editingGroup) editingGroup = groups.find((x) => x.id === editingGroup?.id) ?? editingGroup;
	}

	async function createUser() {
		try {
			await api.post('/users', { Username: newUsername.trim(), Password: newPassword });
			userModal = false; newUsername = ''; newPassword = '';
			status = 'Account created.';
			await load();
		} catch (err) { status = err instanceof Error ? err.message : String(err); }
	}

	function toggleUserSelect(username: string) {
		selectedUsers = selectedUsers.includes(username)
			? selectedUsers.filter((u) => u !== username)
			: [...selectedUsers, username];
	}

	async function runBulkAccount(action: string) {
		if (selectedUsers.length === 0) return;
		if (!(await confirmDialog(`Apply "${action}" to ${selectedUsers.length} selected account(s)?`))) return;
		try {
			const res = await api.post<{ ok: boolean }[]>('/iam/accounts/bulk', { usernames: selectedUsers, action });
			const ok = (res ?? []).filter((x) => x.ok).length;
			status = `Bulk ${action}: ${ok}/${selectedUsers.length} succeeded.`;
			selectedUsers = [];
			await load();
		} catch (err) { status = err instanceof Error ? err.message : String(err); }
	}

	function openRoleModal(role?: IAMRole) {
		if (role) {
			editingRoleId = role.id; roleReadonly = role.system;
			roleName = role.name; roleDesc = role.description ?? ''; rolePerms = [...(role.permissions ?? [])];
		} else {
			editingRoleId = null; roleReadonly = false;
			roleName = ''; roleDesc = ''; rolePerms = ['devices.view'];
		}
		roleModal = true;
	}

	async function saveRole() {
		const body: Record<string, unknown> = { name: roleName.trim(), description: roleDesc.trim(), permissions: rolePerms };
		if (editingRoleId !== null) body.id = editingRoleId;
		await api.post('/iam/roles', body);
		roleModal = false;
		await load();
	}

	async function runSimulate() {
		simDecision = await api.post<EffectiveDecision>('/iam/simulate', {
			username: simUser, permission: simPerm, scope_type: simScopeType, scope_id: simScopeId
		});
	}

	$effect(() => { void inventory.version; void load(); });
</script>

<div class="flex flex-col h-full">
	<div class="page-toolbar shrink-0 md:h-11 border-b border-border bg-surface px-4 flex items-center justify-between gap-2">
		<div class="flex items-center gap-1.5 min-w-0">
			<h1 class="text-sm font-semibold mr-2 shrink-0">Access Control</h1>
			<Button size="sm" variant={tab === 'accounts' ? 'default' : 'ghost'} onclick={() => { tab = 'accounts'; search = ''; }}>Accounts</Button>
			<Button size="sm" variant={tab === 'groups' ? 'default' : 'ghost'} onclick={() => { tab = 'groups'; search = ''; }}>Account Groups</Button>
			<Button size="sm" variant={tab === 'roles' ? 'default' : 'ghost'} onclick={() => { tab = 'roles'; search = ''; }}>Roles</Button>
			<Button size="sm" variant={tab === 'policies' ? 'default' : 'ghost'} onclick={() => { tab = 'policies'; search = ''; }}>Policies</Button>
			<Button size="sm" variant={tab === 'simulator' ? 'default' : 'ghost'} onclick={() => (tab = 'simulator')}>Simulator</Button>
		</div>
		<div class="flex items-center gap-1.5 shrink-0">
			<Button size="sm" variant="ghost" onclick={load}><RefreshCw class="h-3.5 w-3.5" /></Button>
			{#if tab === 'accounts'}
				<Button size="sm" variant="default" onclick={() => (userModal = true)}><UserPlus class="h-3.5 w-3.5" /> New Account</Button>
			{:else if tab === 'groups'}
				<Button size="sm" variant="default" onclick={() => { editingGroup = null; groupModalOpen = true; }}><Plus class="h-3.5 w-3.5" /> New Group</Button>
			{:else if tab === 'roles'}
				<Button size="sm" variant="default" onclick={() => openRoleModal()}><Plus class="h-3.5 w-3.5" /> New Role</Button>
			{:else if tab === 'policies'}
				<Button size="sm" variant="default" onclick={() => { editingPolicy = null; policyModalOpen = true; }}><Plus class="h-3.5 w-3.5" /> New Policy</Button>
			{/if}
		</div>
	</div>

	{#if tab !== 'simulator'}
		<div class="shrink-0 border-b border-border bg-surface/60 px-4 py-2 flex flex-wrap items-center justify-between gap-2">
			<Input bind:value={search} placeholder={`Filter ${tab}...`} class="w-64 h-7.5 text-xs" />
			<div class="flex items-center gap-1.5">
				{#if tab === 'accounts' && selectedUsers.length > 0}
					<span class="text-xs text-muted-foreground mr-1">{selectedUsers.length} selected</span>
					<Button size="sm" variant="secondary" onclick={() => runBulkAccount('enable')}>Enable</Button>
					<Button size="sm" variant="secondary" onclick={() => runBulkAccount('disable')}>Disable</Button>
					<Button size="sm" variant="secondary" onclick={() => runBulkAccount('suspend')}>Suspend</Button>
					<Button size="sm" variant="outline" class="text-destructive" onclick={() => runBulkAccount('revoke_sessions')}>Revoke Sessions</Button>
				{:else if status}
					<span class="text-xs text-muted-foreground">{status}</span>
				{/if}
			</div>
		</div>
	{/if}

	<div class="flex-1 overflow-y-auto">
		{#if tab === 'accounts'}
			<table class="w-full text-xs border-collapse">
				<thead class="sticky top-0 z-10 bg-surface-alt text-muted-foreground border-b border-border">
					<tr>
						<th class="w-8 px-3 py-2"></th>
						<th class="text-left px-3 py-2 font-medium">Username</th>
						<th class="text-left px-3 py-2 font-medium">Display Name</th>
						<th class="text-left px-3 py-2 font-medium">Status</th>
						<th class="text-left px-3 py-2 font-medium">Type</th>
						<th class="text-left px-3 py-2 font-medium">Groups</th>
						<th class="text-left px-3 py-2 font-medium">Roles</th>
						<th class="text-right px-3 py-2 font-medium">Sessions</th>
						<th class="text-right px-3 py-2 font-medium">Manage</th>
					</tr>
				</thead>
				<tbody class="divide-y divide-border/50">
					{#each filteredAccounts as a (a.username)}
						<tr class="hover:bg-surface-alt/40" ondblclick={() => { editingAccount = a; accountModalOpen = true; }}>
							<td class="px-3 py-2"><input type="checkbox" checked={selectedUsers.includes(a.username)} onchange={() => toggleUserSelect(a.username)} /></td>
							<td class="px-3 py-2 font-medium">{a.username}</td>
							<td class="px-3 py-2 text-muted-foreground">{a.display_name || '-'}</td>
							<td class="px-3 py-2"><span class={a.status === 'active' ? 'text-success font-medium' : 'text-destructive font-medium'}>{a.status}</span></td>
							<td class="px-3 py-2 text-muted-foreground">{a.admin ? 'Administrator' : 'Member'}</td>
							<td class="px-3 py-2 text-muted-foreground">{a.groups?.join(', ') || '-'}</td>
							<td class="px-3 py-2 text-muted-foreground">{a.roles?.map((r) => r.role_name).join(', ') || '-'}</td>
							<td class="px-3 py-2 text-right tabular-nums text-muted-foreground">{a.sessions ?? 0}</td>
							<td class="px-3 py-2 text-right">
								<Button size="sm" variant="secondary" onclick={() => { editingAccount = a; accountModalOpen = true; }}>Manage</Button>
							</td>
						</tr>
					{:else}
						<tr><td colspan="9" class="px-3 py-8 text-center text-muted-foreground">No accounts found.</td></tr>
					{/each}
				</tbody>
			</table>
		{:else if tab === 'groups'}
			<table class="w-full text-xs border-collapse">
				<thead class="sticky top-0 z-10 bg-surface-alt text-muted-foreground border-b border-border">
					<tr>
						<th class="text-left px-3 py-2 font-medium">Group</th>
						<th class="text-left px-3 py-2 font-medium">Parent</th>
						<th class="text-left px-3 py-2 font-medium">Members</th>
						<th class="text-left px-3 py-2 font-medium">Roles</th>
						<th class="text-left px-3 py-2 font-medium">Description</th>
						<th class="text-right px-3 py-2 font-medium">Actions</th>
					</tr>
				</thead>
				<tbody class="divide-y divide-border/50">
					{#each filteredGroups as g (g.id)}
						<tr class="hover:bg-surface-alt/40">
							<td class="px-3 py-2 font-medium">{g.name}</td>
							<td class="px-3 py-2 text-muted-foreground">{g.parent_name || '-'}</td>
							<td class="px-3 py-2 text-muted-foreground">{g.members?.length ? `${g.members.length} (${g.members.join(', ')})` : '0'}</td>
							<td class="px-3 py-2 text-muted-foreground">{g.roles?.map((r) => r.role_name).join(', ') || '-'}</td>
							<td class="px-3 py-2 text-muted-foreground">{g.description || '-'}</td>
							<td class="px-3 py-2 text-right">
								<div class="inline-flex items-center gap-1">
									<Button size="sm" variant="secondary" onclick={() => { editingGroup = g; groupModalOpen = true; }}>Manage</Button>
									<Button size="sm" variant="ghost" class="text-destructive" onclick={async () => { await api.del(`/iam/groups/${g.id}`); await load(); }}><Trash2 class="h-3.5 w-3.5" /></Button>
								</div>
							</td>
						</tr>
					{:else}
						<tr><td colspan="6" class="px-3 py-8 text-center text-muted-foreground">No account groups created.</td></tr>
					{/each}
				</tbody>
			</table>
		{:else if tab === 'roles'}
			<table class="w-full text-xs border-collapse">
				<thead class="sticky top-0 z-10 bg-surface-alt text-muted-foreground border-b border-border">
					<tr><th class="text-left px-3 py-2 font-medium">Role</th><th class="text-left px-3 py-2 font-medium">Type</th><th class="text-left px-3 py-2 font-medium">Permissions</th><th class="text-left px-3 py-2 font-medium">Description</th><th class="text-right px-3 py-2 font-medium">Actions</th></tr>
				</thead>
				<tbody class="divide-y divide-border/50">
					{#each filteredRoles as r (r.id)}
						<tr class="hover:bg-surface-alt/40">
							<td class="px-3 py-2 font-medium">{r.name}</td>
							<td class="px-3 py-2 text-muted-foreground">{r.system ? 'System' : 'Custom'}</td>
							<td class="px-3 py-2 text-muted-foreground tabular-nums">{r.permissions?.includes('*') ? 'All' : (r.permissions?.length ?? 0)}</td>
							<td class="px-3 py-2 text-muted-foreground">{r.description || '-'}</td>
							<td class="px-3 py-2 text-right">
								<div class="inline-flex items-center gap-1">
									<Button size="sm" variant="ghost" onclick={() => openRoleModal(r)}>
										{#if r.system}<Eye class="h-3.5 w-3.5" /> View{:else}<Pencil class="h-3.5 w-3.5" /> Edit{/if}
									</Button>
									{#if !r.system}
										<Button size="sm" variant="ghost" class="text-destructive" onclick={async () => { await api.del(`/iam/roles/${r.id}`); await load(); }}><Trash2 class="h-3.5 w-3.5" /></Button>
									{/if}
								</div>
							</td>
						</tr>
					{/each}
				</tbody>
			</table>
		{:else if tab === 'policies'}
			<table class="w-full text-xs border-collapse">
				<thead class="sticky top-0 z-10 bg-surface-alt text-muted-foreground border-b border-border">
					<tr><th class="text-left px-3 py-2 font-medium">Policy</th><th class="text-left px-3 py-2 font-medium">Effect</th><th class="text-left px-3 py-2 font-medium">Scope</th><th class="text-left px-3 py-2 font-medium">Conditions</th><th class="text-left px-3 py-2 font-medium">Bindings</th><th class="text-left px-3 py-2 font-medium">Enabled</th><th class="text-right px-3 py-2 font-medium">Actions</th></tr>
				</thead>
				<tbody class="divide-y divide-border/50">
					{#each filteredPolicies as p (p.id)}
						<tr class="hover:bg-surface-alt/40">
							<td class="px-3 py-2 font-medium">{p.name}</td>
							<td class="px-3 py-2"><span class={p.effect === 'allow' ? 'text-success font-medium' : 'text-destructive font-medium'}>{p.effect.toUpperCase()}</span></td>
							<td class="px-3 py-2 text-muted-foreground">{formatScope(p.scope_type, p.scope_id)}</td>
							<td class="px-3 py-2 text-muted-foreground">{[p.conditions?.device_group, p.conditions?.time_window].filter(Boolean).join(', ') || '-'}</td>
							<td class="px-3 py-2 text-muted-foreground tabular-nums">{p.subjects?.length ?? 0}</td>
							<td class="px-3 py-2 text-muted-foreground">{p.enabled ? 'Yes' : 'No'}</td>
							<td class="px-3 py-2 text-right">
								<div class="inline-flex items-center gap-1">
									<Button size="sm" variant="ghost" onclick={() => { editingPolicy = p; policyModalOpen = true; }}><Pencil class="h-3.5 w-3.5" /> Edit</Button>
									<Button size="sm" variant="ghost" class="text-destructive" onclick={async () => { await api.del(`/iam/policies/${p.id}`); await load(); }}><Trash2 class="h-3.5 w-3.5" /></Button>
								</div>
							</td>
						</tr>
					{:else}
						<tr><td colspan="7" class="px-3 py-8 text-center text-muted-foreground">No policies configured.</td></tr>
					{/each}
				</tbody>
			</table>
		{:else}
			<div class="p-4 max-w-2xl space-y-3 text-xs">
				<div class="flex items-center gap-2 text-sm font-semibold"><ShieldCheck class="h-4 w-4 text-primary" /> Permission Simulator</div>
				<div class="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
					<label class="space-y-1">
						<span class="text-muted-foreground">Account</span>
						<Select bind:value={simUser} class="w-full">
							{#each accounts as a (a.username)}<option value={a.username}>{a.username}</option>{/each}
						</Select>
					</label>
					<label class="space-y-1">
						<span class="text-muted-foreground">Permission</span>
						<Select bind:value={simPerm} class="w-full">
							{#each catalog as p (p.id)}<option value={p.id}>{p.category}: {p.name}</option>{/each}
						</Select>
					</label>
				</div>
				<ScopePicker bind:scopeType={simScopeType} bind:scopeId={simScopeId} />
				<Button variant="default" onclick={runSimulate}>Simulate Decision</Button>

				{#if simDecision}
					<div class="rounded-[4px] border border-border bg-surface p-3.5 space-y-2 select-text">
						<div class="flex items-center gap-2 text-sm font-semibold">
							<span>Verdict:</span>
							<span class={simDecision.allowed ? 'text-success' : 'text-destructive'}>{simDecision.allowed ? 'ALLOWED' : 'DENIED'}</span>
						</div>
						<div class="text-muted-foreground">Reason: <span class="text-foreground">{simDecision.reason}</span></div>
						{#if simDecision.sources?.length}
							<div>
								<div class="text-muted-foreground mb-1">Contributing Sources:</div>
								<ul class="list-disc pl-4 space-y-0.5">{#each simDecision.sources as s}<li>{s}</li>{/each}</ul>
							</div>
						{/if}
						{#if simDecision.restrictions?.length}
							<div>
								<div class="text-destructive mb-1">Explicit Restrictions / Denies:</div>
								<ul class="list-disc pl-4 space-y-0.5 text-destructive">{#each simDecision.restrictions as r}<li>{r}</li>{/each}</ul>
							</div>
						{/if}
					</div>
				{/if}
			</div>
		{/if}
	</div>
</div>

<Modal bind:open={userModal} title="New Account" widthClass="max-w-md" onclose={() => (userModal = false)}>
	<div class="space-y-3">
		<Input bind:value={newUsername} placeholder="Username" />
		<Input bind:value={newPassword} type="password" placeholder="Password (12-72 bytes)" />
	</div>
	{#snippet footer()}
		<Button variant="ghost" onclick={() => (userModal = false)}>Cancel</Button>
		<Button variant="default" onclick={createUser} disabled={!newUsername.trim() || newPassword.length < 12}>Create</Button>
	{/snippet}
</Modal>

<AccountEditorModal bind:open={accountModalOpen} account={editingAccount} {roles} {catalog} onclose={() => (accountModalOpen = false)} onchanged={load} />
<GroupEditorModal bind:open={groupModalOpen} group={editingGroup} allGroups={groups} {accounts} {roles} onclose={() => (groupModalOpen = false)} onchanged={load} />
<PolicyEditorModal bind:open={policyModalOpen} policy={editingPolicy} {catalog} {accounts} {groups} {roles} onclose={() => (policyModalOpen = false)} onsaved={load} />

<Modal bind:open={roleModal} title={roleReadonly ? `System Role: ${roleName}` : editingRoleId !== null ? `Edit Role: ${roleName}` : 'New Role'} widthClass="max-w-2xl" onclose={() => (roleModal = false)}>
	<div class="space-y-3">
		<Input bind:value={roleName} placeholder="Role name" disabled={roleReadonly} />
		<Input bind:value={roleDesc} placeholder="Description" disabled={roleReadonly} />
		<PermissionPicker {catalog} bind:selected={rolePerms} readonly={roleReadonly} />
	</div>
	{#snippet footer()}
		<Button variant="ghost" onclick={() => (roleModal = false)}>{roleReadonly ? 'Close' : 'Cancel'}</Button>
		{#if !roleReadonly}
			<Button variant="default" onclick={saveRole} disabled={!roleName.trim() || rolePerms.length === 0}>Save Role</Button>
		{/if}
	{/snippet}
</Modal>
