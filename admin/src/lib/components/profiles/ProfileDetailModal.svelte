<script lang="ts">
	import { base } from '$app/paths';
	import { CheckCircle2, Download } from 'lucide-svelte';
	import { profilesApi } from '$api/endpoints';
	import type { AgentProfileDetail } from '$api/types';
	import Modal from '$components/ui/Modal.svelte';
	import Button from '$components/ui/Button.svelte';
	import Badge from '$components/ui/Badge.svelte';
	import { formatOS } from '$utils/format';

	interface Props {
		open: boolean;
		profileId: number;
		onclose: () => void;
		onDownload: (group: string, profileId: number) => void;
		onApplied: () => void;
	}

	let { open = $bindable(false), profileId, onclose, onDownload, onApplied }: Props = $props();

	let detail = $state<AgentProfileDetail | null>(null);
	let loading = $state(false);
	let applying = $state(false);
	let msg = $state('');

	async function load() {
		if (!profileId) return;
		loading = true;
		msg = '';
		try {
			detail = await profilesApi.get(profileId);
		} finally {
			loading = false;
		}
	}

	$effect(() => {
		if (open && profileId) load();
	});

	async function applyToOutdated() {
		if (!detail) return;
		applying = true;
		try {
			const res = await profilesApi.apply(detail.profile.id, true);
			msg = `Scheduled update to v${res.version} for ${res.updated} device(s).`;
			await load();
			onApplied();
		} finally {
			applying = false;
		}
	}
</script>

<Modal
	bind:open
	title={detail ? `${detail.profile.group_name} / ${detail.profile.name} (v${detail.profile.version})` : 'Profile Details'}
	subtitle={detail?.profile.description ?? ''}
	widthClass="max-w-3xl"
	{onclose}
>
	{#if loading && !detail}
		<div class="py-10 text-center text-xs text-muted-foreground">Loading profile details...</div>
	{:else if detail}
		<div class="space-y-5">
			<div class="flex flex-wrap items-center gap-2">
				<Button variant="default" onclick={applyToOutdated} disabled={applying}>
					<CheckCircle2 class="h-3.5 w-3.5" />
					{applying ? 'Applying...' : `Apply v${detail.profile.version} to Outdated Devices`}
				</Button>
				<Button variant="secondary" onclick={() => onDownload(detail!.profile.group_name, detail!.profile.id)}>
					<Download class="h-3.5 w-3.5" /> Download Installer
				</Button>
				{#if msg}
					<span class="text-xs text-success">{msg}</span>
				{/if}
			</div>

			<div class="space-y-2">
				<h3 class="text-xs font-semibold text-foreground">Associated Devices ({detail.devices.length})</h3>
				<div class="rounded-md border border-border overflow-hidden">
					<table class="w-full text-xs">
						<thead class="bg-surface-alt text-muted-foreground">
							<tr>
								<th class="text-left px-3 py-1.5 font-medium">Host</th>
								<th class="text-left px-3 py-1.5 font-medium">Platform</th>
								<th class="text-left px-3 py-1.5 font-medium">Version</th>
								<th class="text-left px-3 py-1.5 font-medium">Status</th>
								<th class="text-left px-3 py-1.5 font-medium">Sync</th>
							</tr>
						</thead>
						<tbody class="divide-y divide-border/60">
							{#each detail.devices as d}
								<tr class="hover:bg-surface-alt/40">
									<td class="px-3 py-1.5 font-medium">
										<a href={`${base}/devices/${d.id}`} onclick={onclose} class="hover:underline text-primary">{d.host}</a>
									</td>
									<td class="px-3 py-1.5 text-muted-foreground">{formatOS(d.os)} {d.arch}</td>
									<td class="px-3 py-1.5">v{d.profile_version}</td>
									<td class="px-3 py-1.5">
										<Badge variant={d.up_to_date ? 'success' : 'warning'}>
											{d.up_to_date ? 'Up to date' : 'Outdated'}
										</Badge>
									</td>
									<td class="px-3 py-1.5 text-muted-foreground">{d.sync_status}</td>
								</tr>
							{:else}
								<tr><td colspan="5" class="px-3 py-4 text-center text-muted-foreground">No devices associated with this profile yet.</td></tr>
							{/each}
						</tbody>
					</table>
				</div>
			</div>

			<div class="space-y-2">
				<h3 class="text-xs font-semibold text-foreground">Revision History</h3>
				<div class="rounded-md border border-border overflow-hidden">
					<table class="w-full text-xs">
						<thead class="bg-surface-alt text-muted-foreground">
							<tr>
								<th class="text-left px-3 py-1.5 font-medium">Rev</th>
								<th class="text-left px-3 py-1.5 font-medium">Apps</th>
								<th class="text-left px-3 py-1.5 font-medium">Disk</th>
								<th class="text-left px-3 py-1.5 font-medium">Shots</th>
								<th class="text-left px-3 py-1.5 font-medium">Note</th>
								<th class="text-left px-3 py-1.5 font-medium">By / At</th>
							</tr>
						</thead>
						<tbody class="divide-y divide-border/60">
							{#each detail.revisions as rv}
								<tr>
									<td class="px-3 py-1.5 font-medium">v{rv.version}</td>
									<td class="px-3 py-1.5">{rv.settings.apps_log_enabled ? 'On' : 'Off'}</td>
									<td class="px-3 py-1.5">{rv.settings.disk_log_enabled ? 'On' : 'Off'}</td>
									<td class="px-3 py-1.5">{rv.settings.screenshots_enabled ? 'On' : 'Off'}</td>
									<td class="px-3 py-1.5 text-muted-foreground">{rv.note || '-'}</td>
									<td class="px-3 py-1.5 text-muted-foreground">{rv.created_by}, {rv.created_at}</td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
			</div>
		</div>
	{/if}
</Modal>
