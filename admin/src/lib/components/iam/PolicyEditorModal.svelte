<script lang="ts">
	import { api } from '$api/client';
	import { inventory } from '$stores/inventory.svelte';
	import Button from '$components/ui/Button.svelte';
	import Input from '$components/ui/Input.svelte';
	import Select from '$components/ui/Select.svelte';
	import Modal from '$components/ui/Modal.svelte';
	import PermissionPicker from './PermissionPicker.svelte';
	import ScopePicker from './ScopePicker.svelte';
	import {
		formatScope,
		type AccountGroup,
		type IAMAccount,
		type IAMPolicy,
		type IAMRole,
		type PermissionDef
	} from './types';

	interface Props {
		open: boolean;
		policy: IAMPolicy | null;
		catalog: PermissionDef[];
		accounts: IAMAccount[];
		groups: AccountGroup[];
		roles: IAMRole[];
		onclose: () => void;
		onsaved: () => void;
	}

	let { open = $bindable(false), policy, catalog, accounts, groups, roles, onclose, onsaved }: Props = $props();

	let name = $state('');
	let description = $state('');
	let policyEffect = $state<'allow' | 'deny'>('deny');
	let scopeType = $state('global');
	let scopeId = $state('');
	let perms = $state<string[]>([]);
	let condDevGroup = $state('');
	let condTimeWindow = $state('');
	let subjectType = $state<'user' | 'group' | 'role'>('user');
	let subjectId = $state('');
	let enabled = $state(true);
	let error = $state('');

	$effect(() => {
		if (open) {
			name = policy?.name ?? '';
			description = policy?.description ?? '';
			policyEffect = policy?.effect ?? 'deny';
			scopeType = policy?.scope_type ?? 'global';
			scopeId = policy?.scope_id ?? '';
			perms = [...(policy?.permissions ?? ['devices.view'])];
			condDevGroup = policy?.conditions?.device_group ?? '';
			condTimeWindow = policy?.conditions?.time_window ?? '';
			subjectType = policy?.subjects?.[0]?.subject_type ?? 'user';
			subjectId = policy?.subjects?.[0]?.subject_id ?? '';
			enabled = policy?.enabled ?? true;
			error = '';
		}
	});

	const summary = $derived(
		`${policyEffect.toUpperCase()} ${perms.length} perm(s) on ${formatScope(scopeType, scopeId)}${subjectId ? ` for ${subjectType}:${subjectId}` : ''}`
	);

	async function save() {
		error = '';
		const payload: Record<string, unknown> = {
			name: name.trim(),
			description: description.trim(),
			effect: policyEffect,
			permissions: perms,
			scope_type: scopeType,
			scope_id: scopeId,
			conditions: { device_group: condDevGroup.trim(), time_window: condTimeWindow.trim() },
			enabled,
			priority: policy?.priority ?? 100
		};
		if (policy) payload.id = policy.id;
		if (subjectId.trim()) {
			payload.subjects = [{ subject_type: subjectType, subject_id: subjectId.trim() }];
		}
		try {
			await api.post('/iam/policies', payload);
			onsaved();
			onclose();
		} catch (err) {
			error = err instanceof Error ? err.message : String(err);
		}
	}
</script>

<Modal bind:open title={policy ? `Edit Policy: ${policy.name}` : 'New Policy'} widthClass="max-w-2xl" {onclose}>
	<div class="space-y-3 text-xs">
		<div class="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
			<label class="space-y-1"><span class="text-muted-foreground">Policy Name</span><Input bind:value={name} placeholder="e.g. Block Terminal After Hours" /></label>
			<label class="space-y-1"><span class="text-muted-foreground">Description</span><Input bind:value={description} placeholder="Optional description" /></label>
			<label class="space-y-1">
				<span class="text-muted-foreground">Effect</span>
				<Select bind:value={policyEffect} class="w-full">
					<option value="allow">Allow</option>
					<option value="deny">Deny</option>
				</Select>
			</label>
			<label class="space-y-1">
				<span class="text-muted-foreground">Time Window (UTC, optional)</span>
				<Input bind:value={condTimeWindow} placeholder="e.g. 08:00-18:00" />
			</label>
		</div>

		<div class="space-y-1">
			<span class="text-muted-foreground">Scope</span>
			<ScopePicker bind:scopeType bind:scopeId />
		</div>

		<div class="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
			<label class="space-y-1">
				<span class="text-muted-foreground">Device Group Condition</span>
				<Select bind:value={condDevGroup} class="w-full">
					<option value="">Any device group</option>
					{#each inventory.groups as g (g.Name)}<option value={g.Name}>{g.Name}</option>{/each}
				</Select>
			</label>
			<label class="space-y-1">
				<span class="text-muted-foreground">Bind Subject Type</span>
				<Select bind:value={subjectType} onchange={() => (subjectId = '')} class="w-full">
					<option value="user">User</option>
					<option value="group">Account Group</option>
					<option value="role">Role</option>
				</Select>
			</label>
			<label class="space-y-1">
				<span class="text-muted-foreground">Bind Subject</span>
				{#if subjectType === 'user'}
					<Select bind:value={subjectId} class="w-full">
						<option value="">All users</option>
						{#each accounts as a (a.username)}<option value={a.username}>{a.username}</option>{/each}
					</Select>
				{:else if subjectType === 'group'}
					<Select bind:value={subjectId} class="w-full">
						<option value="">Select group</option>
						{#each groups as g (g.id)}<option value={String(g.id)}>{g.name}</option>{/each}
					</Select>
				{:else}
					<Select bind:value={subjectId} class="w-full">
						<option value="">Select role</option>
						{#each roles as r (r.id)}<option value={String(r.id)}>{r.name}</option>{/each}
					</Select>
				{/if}
			</label>
		</div>

		<PermissionPicker {catalog} bind:selected={perms} />

		<div class="flex items-center justify-between gap-2 pt-1">
			<label class="inline-flex items-center gap-2">
				<input type="checkbox" bind:checked={enabled} />
				<span>Policy Enabled</span>
			</label>
			<span class="text-[11px] text-muted-foreground truncate">{summary}</span>
		</div>
		{#if error}<div class="text-destructive">{error}</div>{/if}
	</div>
	{#snippet footer()}
		<Button variant="ghost" onclick={onclose}>Cancel</Button>
		<Button variant="default" onclick={save} disabled={!name.trim() || perms.length === 0}>Save Policy</Button>
	{/snippet}
</Modal>
