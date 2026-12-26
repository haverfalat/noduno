<script lang="ts">
	import { RefreshCw, Trash2, Plus, Check, KeyRound } from 'lucide-svelte';
	import { api } from '$api/client';
	import { inventory } from '$stores/inventory.svelte';
	import Button from '$components/ui/Button.svelte';
	import Input from '$components/ui/Input.svelte';
	import Select from '$components/ui/Select.svelte';
	import Modal from '$components/ui/Modal.svelte';
	import ScopePicker from './ScopePicker.svelte';
	import {
		formatScope,
		type DirectPermission,
		type EffectiveDecision,
		type IAMAccount,
		type IAMRole,
		type PermissionDef,
		type RoleAssignment
	} from './types';

	interface Props {
		open: boolean;
		account: IAMAccount | null;
		roles: IAMRole[];
		catalog: PermissionDef[];
		onclose: () => void;
		onchanged: () => void;
	}

	let { open = $bindable(false), account, roles, catalog, onclose, onchanged }: Props = $props();

	let tab = $state<'access' | 'overrides' | 'effective' | 'profile'>('access');
	let status = $state('');

	let assignedRoles = $state<RoleAssignment[]>([]);
	let directPerms = $state<DirectPermission[]>([]);

	let addRoleId = $state(0);
	let addRoleScopeType = $state('global');
	let addRoleScopeId = $state('');

	let ovPerm = $state('');
	let ovEffect = $state<'allow' | 'deny'>('allow');
	let ovScopeType = $state('global');
	let ovScopeId = $state('');

	let effScopeType = $state('global');
	let effScopeId = $state('');
	let effFilter = $state('');
	let effective = $state<EffectiveDecision[]>([]);

	let displayName = $state('');
	let email = $state('');
	let acctStatus = $state('active');
	let notes = $state('');
	let isAdmin = $state(false);
	let newPw = $state('');
	let confirmPw = $state('');

	const selectedRoleDef = $derived(roles.find((r) => r.id === Number(addRoleId)) ?? null);
	const filteredEff = $derived.by(() => {
		const q = effFilter.trim().toLowerCase();
		if (!q) return effective;
		return effective.filter(
			(d) => d.permission.toLowerCase().includes(q) || d.reason.toLowerCase().includes(q)
		);
	});

	$effect(() => {
		if (open && account) {
			tab = 'access';
			status = '';
			assignedRoles = [...(account.roles ?? [])];
			directPerms = [...(account.direct_permissions ?? [])];
			addRoleId = roles[0]?.id ?? 0;
			addRoleScopeType = 'global';
			addRoleScopeId = '';
			ovPerm = catalog[0]?.id ?? 'devices.view';
			ovEffect = 'allow';
			ovScopeType = 'global';
			ovScopeId = '';
			effScopeType = 'global';
			effScopeId = '';
			displayName = account.display_name ?? '';
			email = account.email ?? '';
			acctStatus = account.status || 'active';
			notes = account.notes ?? '';
			isAdmin = account.admin;
			newPw = '';
			confirmPw = '';
			void loadEffective();
		}
	});

	function grantRoleFor(groupName: string): string {
		if (!account) return 'none';
		return inventory.grants.find((g) => g.Username === account.username && g.Group === groupName)?.Role ?? 'none';
	}

	async function setGroupAccess(groupName: string, role: string) {
		if (!account) return;
		status = `Saving ${groupName}...`;
		try {
			await api.post('/access', { Username: account.username, Group: groupName, Role: role });
			await inventory.refresh(true);
			await loadEffective();
			status = `Saved ${groupName}: ${role}`;
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		}
	}

	async function assignRole() {
		if (!account || !selectedRoleDef) return;
		const ra: RoleAssignment = {
			role_id: selectedRoleDef.id,
			role_name: selectedRoleDef.name,
			scope_type: addRoleScopeType,
			scope_id: addRoleScopeId
		};
		try {
			await api.post(`/iam/accounts/${encodeURIComponent(account.username)}/roles`, ra);
			if (!assignedRoles.some((x) => x.role_id === ra.role_id && x.scope_type === ra.scope_type && x.scope_id === ra.scope_id)) {
				assignedRoles = [...assignedRoles, ra];
			}
			status = `Assigned ${ra.role_name}.`;
			void loadEffective();
			onchanged();
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		}
	}

	async function deleteWithBody(path: string, body: unknown) {
		const { apiUrl, authToken } = await import('$api/client');
		const r = await fetch(apiUrl(path), {
			method: 'DELETE',
			headers: { Authorization: `Bearer ${authToken()}`, 'Content-Type': 'application/json' },
			body: JSON.stringify(body)
		});
		if (!r.ok) throw new Error((await r.text()) || `HTTP ${r.status}`);
	}

	async function doRemoveRole(ra: RoleAssignment) {
		if (!account) return;
		try {
			await deleteWithBody(`/iam/accounts/${encodeURIComponent(account.username)}/roles`, ra);
			assignedRoles = assignedRoles.filter(
				(x) => !(x.role_id === ra.role_id && x.scope_type === ra.scope_type && x.scope_id === ra.scope_id)
			);
			status = `Removed role ${ra.role_name}.`;
			void loadEffective();
			onchanged();
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		}
	}

	async function applyOverride() {
		if (!account || !ovPerm) return;
		const dp: DirectPermission = { permission: ovPerm, effect: ovEffect, scope_type: ovScopeType, scope_id: ovScopeId };
		try {
			await api.post(`/iam/accounts/${encodeURIComponent(account.username)}/permissions`, dp);
			const next = directPerms.filter(
				(x) => !(x.permission === dp.permission && x.scope_type === dp.scope_type && x.scope_id === dp.scope_id)
			);
			directPerms = [...next, dp];
			status = `Saved ${dp.effect.toUpperCase()} override for ${dp.permission}.`;
			void loadEffective();
			onchanged();
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		}
	}

	async function removeOverride(dp: DirectPermission) {
		if (!account) return;
		try {
			await deleteWithBody(`/iam/accounts/${encodeURIComponent(account.username)}/permissions`, dp);
			directPerms = directPerms.filter(
				(x) => !(x.permission === dp.permission && x.scope_type === dp.scope_type && x.scope_id === dp.scope_id)
			);
			status = `Removed override for ${dp.permission}.`;
			void loadEffective();
			onchanged();
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		}
	}

	async function loadEffective() {
		if (!account) return;
		const qs = effScopeType !== 'global'
			? `?scope_type=${encodeURIComponent(effScopeType)}&scope_id=${encodeURIComponent(effScopeId)}`
			: '';
		try {
			effective = (await api.get<EffectiveDecision[]>(`/iam/accounts/${encodeURIComponent(account.username)}/effective${qs}`)) ?? [];
		} catch {
			effective = [];
		}
	}

	async function saveProfile() {
		if (!account) return;
		try {
			await api.put(`/iam/accounts/${encodeURIComponent(account.username)}`, {
				display_name: displayName,
				email,
				status: acctStatus,
				notes,
				admin: isAdmin
			});
			status = 'Account profile saved.';
			void loadEffective();
			onchanged();
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		}
	}

	async function resetPassword() {
		if (!account) return;
		if (newPw !== confirmPw) { status = 'Passwords do not match.'; return; }
		if (newPw.length < 12 || newPw.length > 72) { status = 'Password must be 12 to 72 bytes.'; return; }
		try {
			await api.post(`/users/${encodeURIComponent(account.username)}/password`, { new_password: newPw });
			newPw = ''; confirmPw = '';
			status = `Updated password for ${account.username}.`;
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		}
	}

	async function revokeSessions() {
		if (!account) return;
		try {
			await api.post(`/iam/accounts/${encodeURIComponent(account.username)}/revoke-sessions`);
			status = 'All active sessions revoked.';
			onchanged();
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		}
	}
</script>

<Modal bind:open title={account ? `Account: ${account.username}` : 'Account'} widthClass="max-w-3xl" {onclose}>
	{#if account}
		<div class="space-y-3">
			<div class="flex items-center justify-between gap-2 border-b border-border pb-2">
				<div class="flex items-center gap-1">
					<Button size="sm" variant={tab === 'access' ? 'default' : 'ghost'} onclick={() => (tab = 'access')}>Access & Roles</Button>
					<Button size="sm" variant={tab === 'overrides' ? 'default' : 'ghost'} onclick={() => (tab = 'overrides')}>Direct Overrides</Button>
					<Button size="sm" variant={tab === 'effective' ? 'default' : 'ghost'} onclick={() => { tab = 'effective'; void loadEffective(); }}>Effective Permissions</Button>
					<Button size="sm" variant={tab === 'profile' ? 'default' : 'ghost'} onclick={() => (tab = 'profile')}>Profile & Password</Button>
				</div>
				{#if status}<span class="text-xs text-muted-foreground truncate">{status}</span>{/if}
			</div>

			{#if tab === 'access'}
				<div class="space-y-4">
					<div class="space-y-2">
						<h3 class="text-xs font-semibold text-foreground">Device Group Access</h3>
						{#if inventory.groups.length === 0}
							<div class="text-xs text-muted-foreground">No device groups created yet.</div>
						{:else}
							<div class="divide-y divide-border/50 rounded-[4px] border border-border">
								{#each inventory.groups as dg (dg.Name)}
									<div class="flex items-center justify-between gap-3 px-3 py-1.5 text-xs">
										<span class="font-medium">{dg.Name}</span>
										<Select
											value={grantRoleFor(dg.Name)}
											onchange={(e) => setGroupAccess(dg.Name, (e.currentTarget as HTMLSelectElement).value)}
											class="w-48 h-7.5 text-xs"
										>
											<option value="none">No Access</option>
											<option value="viewer">Viewer (Read-Only)</option>
											<option value="operator">Operator (Full Control)</option>
										</Select>
									</div>
								{/each}
							</div>
						{/if}
					</div>

					<div class="space-y-2">
						<h3 class="text-xs font-semibold text-foreground">Assigned IAM Roles</h3>
						{#if assignedRoles.length === 0}
							<div class="text-xs text-muted-foreground">No IAM roles assigned directly to this account.</div>
						{:else}
							<div class="divide-y divide-border/50 rounded-[4px] border border-border">
								{#each assignedRoles as ra}
									<div class="flex items-center justify-between gap-2 px-3 py-1.5 text-xs">
										<div>
											<span class="font-medium">{ra.role_name}</span>
											<span class="text-muted-foreground ml-2">{formatScope(ra.scope_type, ra.scope_id)}</span>
										</div>
										<Button size="sm" variant="ghost" class="text-destructive" onclick={() => doRemoveRole(ra)}>
											<Trash2 class="h-3.5 w-3.5" /> Remove
										</Button>
									</div>
								{/each}
							</div>
						{/if}
					</div>

					<div class="space-y-2 rounded-[4px] border border-border bg-surface-alt/25 p-3">
						<h3 class="text-xs font-semibold text-foreground">Add IAM Role</h3>
						<div class="grid grid-cols-1 sm:grid-cols-2 gap-2">
							<Select bind:value={addRoleId} class="w-full">
								{#each roles as r (r.id)}<option value={r.id}>{r.name}</option>{/each}
							</Select>
							<Button size="sm" variant="default" onclick={assignRole} disabled={!selectedRoleDef}>
								<Plus class="h-3.5 w-3.5" /> Assign Role
							</Button>
						</div>
						<ScopePicker bind:scopeType={addRoleScopeType} bind:scopeId={addRoleScopeId} />
						{#if selectedRoleDef}
							<div class="text-[11px] text-muted-foreground">
								{selectedRoleDef.system ? 'System Role' : 'Custom Role'}: {selectedRoleDef.description || 'No description'} ({selectedRoleDef.permissions?.includes('*') ? 'All' : (selectedRoleDef.permissions?.length ?? 0)} permissions)
							</div>
						{/if}
					</div>
				</div>
			{:else if tab === 'overrides'}
				<div class="space-y-4">
					<div class="space-y-2 rounded-[4px] border border-border bg-surface-alt/25 p-3">
						<h3 class="text-xs font-semibold text-foreground">Add Direct Permission Override</h3>
						<div class="grid grid-cols-1 sm:grid-cols-3 gap-2">
							<Select bind:value={ovPerm} class="sm:col-span-2 w-full">
								{#each catalog as p (p.id)}<option value={p.id}>{p.category}: {p.name}</option>{/each}
							</Select>
							<Select bind:value={ovEffect} class="w-full">
								<option value="allow">Allow</option>
								<option value="deny">Deny (Overrides Roles)</option>
							</Select>
						</div>
						<ScopePicker bind:scopeType={ovScopeType} bind:scopeId={ovScopeId} />
						<Button size="sm" variant="default" onclick={applyOverride}><Check class="h-3.5 w-3.5" /> Apply Override</Button>
					</div>

					<div class="space-y-2">
						<h3 class="text-xs font-semibold text-foreground">Active Direct Overrides</h3>
						{#if directPerms.length === 0}
							<div class="text-xs text-muted-foreground">No direct overrides set.</div>
						{:else}
							<div class="divide-y divide-border/50 rounded-[4px] border border-border">
								{#each directPerms as dp}
									<div class="flex items-center justify-between gap-2 px-3 py-1.5 text-xs">
										<div>
											<span class={dp.effect === 'allow' ? 'text-success font-medium' : 'text-destructive font-medium'}>{dp.effect.toUpperCase()}</span>
											<span class="font-medium ml-2">{dp.permission}</span>
											<span class="text-muted-foreground ml-2">{formatScope(dp.scope_type, dp.scope_id)}</span>
										</div>
										<Button size="sm" variant="ghost" class="text-destructive" onclick={() => removeOverride(dp)}>
											<Trash2 class="h-3.5 w-3.5" />
										</Button>
									</div>
								{/each}
							</div>
						{/if}
					</div>
				</div>
			{:else if tab === 'effective'}
				<div class="space-y-2.5">
					<div class="flex flex-wrap items-center gap-2">
						<Input bind:value={effFilter} placeholder="Filter permissions..." class="flex-1 min-w-40" />
						<div class="w-72">
							<ScopePicker bind:scopeType={effScopeType} bind:scopeId={effScopeId} />
						</div>
						<Button size="sm" variant="secondary" onclick={loadEffective}><RefreshCw class="h-3.5 w-3.5" /> Check</Button>
					</div>
					<div class="max-h-72 overflow-y-auto rounded-[4px] border border-border">
						<table class="w-full text-xs border-collapse">
							<thead class="sticky top-0 bg-surface-alt text-muted-foreground border-b border-border">
								<tr><th class="text-left px-3 py-1.5">Permission</th><th class="text-left px-3 py-1.5">Result</th><th class="text-left px-3 py-1.5">Reason / Sources</th></tr>
							</thead>
							<tbody class="divide-y divide-border/40">
								{#each filteredEff as d (d.permission)}
									<tr>
										<td class="px-3 py-1.5 font-medium">{d.permission}</td>
										<td class="px-3 py-1.5"><span class={d.allowed ? 'text-success font-medium' : 'text-destructive font-medium'}>{d.allowed ? 'ALLOWED' : 'DENIED'}</span></td>
										<td class="px-3 py-1.5 text-muted-foreground">{d.restrictions?.length ? `RESTRICTED: ${d.restrictions.join('; ')}` : d.sources?.length ? d.sources.join('; ') : d.reason}</td>
									</tr>
								{/each}
							</tbody>
						</table>
					</div>
				</div>
			{:else}
				<div class="space-y-4">
					<div class="grid grid-cols-1 sm:grid-cols-2 gap-3 text-xs">
						<label class="space-y-1"><span class="text-muted-foreground">Display Name</span><Input bind:value={displayName} /></label>
						<label class="space-y-1"><span class="text-muted-foreground">Email</span><Input bind:value={email} /></label>
						<label class="space-y-1">
							<span class="text-muted-foreground">Status</span>
							<Select bind:value={acctStatus} class="w-full">
								<option value="active">active</option>
								<option value="disabled">disabled</option>
								<option value="suspended">suspended</option>
								<option value="pending">pending</option>
								<option value="expired">expired</option>
							</Select>
						</label>
						<label class="space-y-1"><span class="text-muted-foreground">Notes</span><Input bind:value={notes} /></label>
					</div>
					<label class="inline-flex items-center gap-2 text-xs">
						<input type="checkbox" bind:checked={isAdmin} />
						<span>Built-in Administrator</span>
					</label>
					<div class="flex items-center gap-2">
						<Button size="sm" variant="default" onclick={saveProfile}><Check class="h-3.5 w-3.5" /> Save Account</Button>
						<Button size="sm" variant="outline" class="text-destructive" onclick={revokeSessions}>Revoke All Sessions</Button>
					</div>

					<div class="border-t border-border pt-3 space-y-2">
						<h3 class="text-xs font-semibold text-foreground">Reset Password</h3>
						<div class="grid grid-cols-1 sm:grid-cols-3 gap-2">
							<Input bind:value={newPw} type="password" placeholder="New password (12-72 bytes)" />
							<Input bind:value={confirmPw} type="password" placeholder="Confirm password" />
							<Button size="sm" variant="secondary" onclick={resetPassword} disabled={!newPw}><KeyRound class="h-3.5 w-3.5" /> Update Password</Button>
						</div>
					</div>
				</div>
			{/if}
		</div>
	{/if}
	{#snippet footer()}
		<Button variant="secondary" onclick={onclose}>Close</Button>
	{/snippet}
</Modal>
