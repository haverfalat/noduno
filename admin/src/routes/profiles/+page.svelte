<script lang="ts">
	import { Plus, Edit3, Info, Download, Trash2, RefreshCw } from 'lucide-svelte';
	import { profilesApi } from '$api/endpoints';
	import { inventory } from '$stores/inventory.svelte';
	import { confirmDialog } from '$stores/dialog.svelte';
	import type { AgentProfile } from '$api/types';
	import Button from '$components/ui/Button.svelte';
	import Badge from '$components/ui/Badge.svelte';
	import ProfileFormModal from '$components/profiles/ProfileFormModal.svelte';
	import ProfileDetailModal from '$components/profiles/ProfileDetailModal.svelte';
	import InstallerModal from '$components/profiles/InstallerModal.svelte';

	let profiles = $state<AgentProfile[]>([]);
	let loading = $state(false);
	let formOpen = $state(false);
	let editing = $state<AgentProfile | null>(null);
	let detailOpen = $state(false);
	let detailId = $state(0);
	let installerOpen = $state(false);
	let installerGroup = $state('');
	let installerProfileId = $state(0);

	async function load() {
		loading = true;
		try {
			profiles = (await profilesApi.list()) ?? [];
		} finally {
			loading = false;
		}
	}

	$effect(() => {
		void inventory.version;
		void load();
	});

	async function removeProfile(p: AgentProfile) {
		if (!(await confirmDialog(`Delete profile "${p.name}"? Existing devices and historical logs are preserved.`))) return;
		await profilesApi.remove(p.id);
		await load();
	}
</script>

<div class="flex flex-col h-full">
	<div class="page-toolbar shrink-0 md:h-11 border-b border-border bg-surface px-4 flex items-center justify-between gap-2">
		<h1 class="text-sm font-semibold text-foreground">Agent Profiles</h1>
		<div class="flex items-center gap-2">
			<Button variant="ghost" size="icon" onclick={load}><RefreshCw class={`h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`} /></Button>
			<Button variant="default" onclick={() => { editing = null; formOpen = true; }}>
				<Plus class="h-3.5 w-3.5" /> New Profile
			</Button>
		</div>
	</div>

	<div class="flex-1 overflow-y-auto">
		<table class="w-full text-xs border-collapse">
			<thead class="sticky top-0 z-10 bg-surface-alt text-muted-foreground border-b border-border">
					<tr>
						<th class="text-left px-3 py-2 font-medium">Group</th>
						<th class="text-left px-3 py-2 font-medium">Profile</th>
						<th class="text-left px-3 py-2 font-medium">Version</th>
						<th class="text-left px-3 py-2 font-medium">Applications</th>
						<th class="text-left px-3 py-2 font-medium">Disk</th>
						<th class="text-left px-3 py-2 font-medium">Screenshots</th>
						<th class="text-left px-3 py-2 font-medium">Devices</th>
						<th class="text-right px-3 py-2 font-medium">Actions</th>
					</tr>
				</thead>
				<tbody class="divide-y divide-border/50">
					{#each profiles as p (p.id)}
						<tr class="hover:bg-surface-alt/40">
							<td class="px-3 py-2 text-muted-foreground">{p.group_name}</td>
							<td class="px-3 py-2">
								<div class="font-semibold text-foreground">{p.name}</div>
								{#if p.description}
									<div class="text-[11px] text-muted-foreground">{p.description}</div>
								{/if}
							</td>
							<td class="px-3 py-2">v{p.version}</td>
							<td class="px-3 py-2"><Badge variant={p.settings.apps_log_enabled ? 'success' : 'muted'}>{p.settings.apps_log_enabled ? 'On' : 'Off'}</Badge></td>
							<td class="px-3 py-2"><Badge variant={p.settings.disk_log_enabled ? 'success' : 'muted'}>{p.settings.disk_log_enabled ? 'On' : 'Off'}</Badge></td>
							<td class="px-3 py-2"><Badge variant={p.settings.screenshots_enabled ? 'success' : 'muted'}>{p.settings.screenshots_enabled ? 'On' : 'Off'}</Badge></td>
							<td class="px-3 py-2">{p.device_count}</td>
							<td class="px-3 py-2">
								<div class="flex items-center justify-end gap-1">
									<Button size="sm" variant="ghost" onclick={() => { detailId = p.id; detailOpen = true; }}><Info class="h-3.5 w-3.5" /> Details</Button>
									<Button size="sm" variant="ghost" onclick={() => { editing = p; formOpen = true; }}><Edit3 class="h-3.5 w-3.5" /> Edit</Button>
									<Button size="sm" variant="secondary" onclick={() => { installerGroup = p.group_name; installerProfileId = p.id; installerOpen = true; }}>
										<Download class="h-3.5 w-3.5" /> Installer
									</Button>
									<Button size="sm" variant="ghost" class="text-destructive" onclick={() => removeProfile(p)}>
										<Trash2 class="h-3.5 w-3.5" />
									</Button>
								</div>
							</td>
						</tr>
					{:else}
						<tr><td colspan="8" class="px-3 py-10 text-center text-muted-foreground">No Agent Profiles yet. Click New Profile to create one.</td></tr>
					{/each}
			</tbody>
		</table>
	</div>
</div>

<ProfileFormModal bind:open={formOpen} existing={editing} onclose={() => (formOpen = false)} onsaved={load} />

<ProfileDetailModal
	bind:open={detailOpen}
	profileId={detailId}
	onclose={() => (detailOpen = false)}
	onDownload={(g, pid) => {
		detailOpen = false;
		installerGroup = g;
		installerProfileId = pid;
		installerOpen = true;
	}}
	onApplied={load}
/>

<InstallerModal
	bind:open={installerOpen}
	group={installerGroup}
	initialProfileId={installerProfileId}
	onclose={() => (installerOpen = false)}
/>
