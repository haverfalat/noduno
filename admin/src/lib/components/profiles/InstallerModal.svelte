<script lang="ts">
	import { Download, Plus } from 'lucide-svelte';
	import { profilesApi } from '$api/endpoints';
	import { apiUrl, fetchBlob } from '$api/client';
	import type { AgentProfile } from '$api/types';
	import Modal from '$components/ui/Modal.svelte';
	import Button from '$components/ui/Button.svelte';
	import Select from '$components/ui/Select.svelte';
	import CopyField from '$components/common/CopyField.svelte';

	interface Props {
		open: boolean;
		group: string;
		initialProfileId?: number;
		onclose: () => void;
		onCreateProfile?: (group: string) => void;
	}

	let { open = $bindable(false), group, initialProfileId = 0, onclose, onCreateProfile }: Props = $props();

	const platforms = [
		'windows/amd64',
		'windows/arm64',
		'darwin/arm64',
		'darwin/amd64',
		'linux/amd64',
		'linux/arm64',
		'android/arm64'
	];

	let profiles = $state<AgentProfile[]>([]);
	let selectedProfileId = $state(0);
	let platform = $state('windows/amd64');
	let downloading = $state(false);
	let error = $state('');

	$effect(() => {
		if (open && group) {
			error = '';
			profilesApi.listGroup(group).then((rows) => {
				profiles = rows ?? [];
				if (initialProfileId && profiles.some((p) => p.id === initialProfileId)) {
					selectedProfileId = initialProfileId;
				} else if (profiles.length > 0) {
					selectedProfileId = profiles[0].id;
				} else {
					selectedProfileId = 0;
				}
			}).catch(() => {
				profiles = [];
				selectedProfileId = 0;
			});
		}
	});

	const activeProfile = $derived(profiles.find((p) => p.id === Number(selectedProfileId)));

	const directUrl = $derived(
		activeProfile
			? apiUrl(`/${encodeURIComponent(group)}/p/${activeProfile.id}/${platform}`)
			: apiUrl(`/${encodeURIComponent(group)}/${platform}`)
	);

	async function downloadInstaller() {
		downloading = true;
		error = '';
		try {
			const path = activeProfile
				? `/groups/${encodeURIComponent(group)}/profiles/${activeProfile.id}/agent/${platform}`
				: `/groups/${encodeURIComponent(group)}/agent/${platform}`;
			const blob = await fetchBlob(path);
			const ext = platform.startsWith('windows/') ? '.exe' : platform.startsWith('android/') ? '.apk' : '';
			const baseName = activeProfile
				? `noduno-agent-${activeProfile.name.replace(/\s+/g, '-')}`
				: `noduno-agent-${group}`;
			const url = URL.createObjectURL(blob);
			const a = document.createElement('a');
			a.href = url;
			a.download = `${baseName}${ext}`;
			a.click();
			URL.revokeObjectURL(url);
		} catch (err) {
			error = err instanceof Error ? err.message : String(err);
		} finally {
			downloading = false;
		}
	}
</script>

<Modal bind:open title={`Agent Installer: ${group}`} widthClass="max-w-2xl" {onclose}>
	<div class="space-y-4">
		<div class="space-y-1.5">
			<div class="flex items-center justify-between">
				<span class="text-xs font-medium text-muted-foreground">Agent Profile</span>
				{#if onCreateProfile}
					<Button size="sm" variant="ghost" onclick={() => onCreateProfile?.(group)}>
						<Plus class="h-3.5 w-3.5" /> New Profile
					</Button>
				{/if}
			</div>
			<Select bind:value={selectedProfileId} class="w-full">
				{#each profiles as p}
					<option value={p.id}>{p.name} (v{p.version})</option>
				{/each}
				<option value={0}>Default (no profile)</option>
			</Select>
			{#if activeProfile}
				<p class="text-[11px] text-muted-foreground">
					Apps: {activeProfile.settings.apps_log_enabled ? 'On' : 'Off'} ,
					Disk: {activeProfile.settings.disk_log_enabled ? 'On' : 'Off'} ,
					Screenshots: {activeProfile.settings.screenshots_enabled ? `On (${activeProfile.settings.screenshot_interval_sec ?? 60}s)` : 'Off'}
				</p>
			{:else if profiles.length === 0}
				<p class="text-[11px] text-warning">
					No Agent Profiles exist for {group} yet. Create one to preconfigure Applications, Disk Activity, and Screenshots logging.
				</p>
			{/if}
		</div>

		<label class="block space-y-1.5">
			<span class="text-xs font-medium text-muted-foreground">Target Platform</span>
			<Select bind:value={platform} class="w-full">
				{#each platforms as pl}
					<option value={pl}>{pl}</option>
				{/each}
			</Select>
		</label>

		<CopyField label="Direct Download URL" value={directUrl} />

		{#if error}
			<div class="rounded-md bg-destructive/15 px-3 py-2 text-xs text-destructive">{error}</div>
		{/if}
	</div>

	{#snippet footer()}
		<Button variant="ghost" onclick={onclose}>Close</Button>
		<Button variant="default" onclick={downloadInstaller} disabled={downloading}>
			<Download class="h-3.5 w-3.5" />
			{downloading ? 'Preparing...' : 'Download Installer'}
		</Button>
	{/snippet}
</Modal>
