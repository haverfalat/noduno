<script lang="ts">
	import { goto } from '$app/navigation';
	import { base } from '$app/paths';
	import { RotateCw, ShieldOff, Trash2, AlertTriangle } from 'lucide-svelte';
	import { api } from '$api/client';
	import { devicesApi } from '$api/endpoints';
	import { sysMgmtCall } from '$api/session';
	import { inventory } from '$stores/inventory.svelte';
	import { confirmDialog } from '$stores/dialog.svelte';
	import type { DeviceConfigState } from '$api/types';
	import Button from '$components/ui/Button.svelte';
	import Badge from '$components/ui/Badge.svelte';
	import AgentConfigFields from './AgentConfigFields.svelte';
	import { normalizeAgentConfig, toAgentConfigPayload, type AgentConfigForm } from './agentConfig';

	interface Props {
		deviceId: number;
		host?: string;
		online?: boolean;
	}

	let { deviceId, host = 'device', online = false }: Props = $props();
	let cfg = $state<DeviceConfigState | null>(null);
	let form = $state<AgentConfigForm>(normalizeAgentConfig());
	let status = $state('');
	let dangerStatus = $state('');
	let saving = $state(false);
	const locked = $derived(cfg?.effective.allow_remote_override === false);

	let initialized = false;
	async function load(syncForm = true) {
		cfg = await devicesApi.getConfig(deviceId);
		if (syncForm || !initialized) {
			initialized = true;
			form = normalizeAgentConfig(cfg.effective);
		}
	}

	$effect(() => {
		void inventory.version;
		if (deviceId) void load(!initialized);
	});

	$effect(() => {
		if (cfg?.sync_status !== 'pending') return;
		const timer = setInterval(() => { void load(false).catch(() => {}); }, 5000);
		return () => clearInterval(timer);
	});

	async function saveOverride() {
		saving = true;
		status = '';
		try {
			const payload = toAgentConfigPayload(form);
			cfg = await devicesApi.updateConfig(deviceId, {
				heartbeat_sec: payload.heartbeat_sec,
				monitor_sec: payload.monitor_sec,
				allow_screen: payload.allow_screen,
				allow_camera: payload.allow_camera,
				allow_audio: payload.allow_audio,
				allow_audio_listen: payload.allow_audio_listen,
				allow_audio_talk: payload.allow_audio_talk,
				allow_terminal: payload.allow_terminal,
				allow_files: payload.allow_files,
				allow_clipboard: payload.allow_clipboard,
				allow_remote_override: payload.allow_remote_override,
				apps_log_enabled: payload.apps_log_enabled,
				apps_min_usage_sec: payload.apps_min_usage_sec,
				disk_log_enabled: payload.disk_log_enabled,
				disk_watch_other_drives: payload.disk_watch_other_drives,
				disk_watch_all_files: payload.disk_watch_all_files,
				screenshots_enabled: payload.screenshots_enabled,
				screenshot_interval_sec: payload.screenshot_interval_sec,
				screenshot_skip_idle: payload.screenshot_skip_idle
			});
			status = 'Settings saved.';
		} catch (err) {
			status = err instanceof Error ? err.message : String(err);
		} finally {
			saving = false;
		}
	}

	async function clearOverrides() {
		saving = true;
		status = '';
		try {
			cfg = await devicesApi.updateConfig(deviceId, null);
			await load();
			status = 'Device overrides cleared. Reverted to assigned profile.';
		} finally {
			saving = false;
		}
	}

	async function restartAgent() {
		if (!(await confirmDialog(`Restart the Noduno agent worker on ${host}?`))) return;
		dangerStatus = 'Restarting agent...';
		try {
			await sysMgmtCall(deviceId, { op: 'agent.restart' });
			dangerStatus = 'Agent restart requested.';
		} catch (err) {
			dangerStatus = err instanceof Error ? err.message : String(err);
		}
	}

	async function revokeDevice() {
		if (!(await confirmDialog(`Revoke authentication credentials for ${host}? The agent will disconnect and cannot reconnect. Audit logs are preserved.`))) return;
		dangerStatus = 'Revoking credentials...';
		try {
			await api.post(`/devices/${deviceId}/revoke`);
			dangerStatus = 'Device credential revoked and decommissioned.';
			await inventory.refresh();
		} catch (err) {
			dangerStatus = err instanceof Error ? err.message : String(err);
		}
	}

	async function removeDevice() {
		if (!(await confirmDialog(`Remove device record for ${host}? Audit logs are preserved on the server.`))) return;
		dangerStatus = 'Removing device record...';
		try {
			await devicesApi.remove(deviceId);
			await inventory.refresh();
			if (window.opener) window.close();
			else await goto(`${base}/devices`);
		} catch (err) {
			dangerStatus = err instanceof Error ? err.message : String(err);
		}
	}

	async function uninstallAndWipe() {
		if (!(await confirmDialog(`Completely uninstall the Noduno agent from ${host} (stops service, removes agent files, and deletes device record while keeping server audit logs)?`))) return;
		dangerStatus = 'Triggering full agent uninstall & wipe...';
		try {
			await sysMgmtCall(deviceId, { op: 'agent.uninstall' });
			await devicesApi.remove(deviceId);
			await inventory.refresh();
			if (window.opener) window.close();
			else await goto(`${base}/devices`);
		} catch (err) {
			dangerStatus = err instanceof Error ? err.message : String(err);
		}
	}
</script>

<div class="space-y-4">
	{#if cfg}
		<div class="rounded-md border border-border bg-surface p-4 space-y-4">
			<div class="flex flex-wrap items-center justify-between gap-2 border-b border-border pb-3">
				<div>
					<h2 class="text-sm font-semibold">Agent Profile & Device Overrides</h2>
					<p class="text-xs text-muted-foreground">Disabling a feature stops new collection without deleting historical records.</p>
				</div>
				<div class="flex flex-wrap items-center gap-2">
					{#if cfg.profile_id}
						<Badge variant={cfg.up_to_date ? 'success' : 'warning'}>
							{cfg.profile_name} v{cfg.profile_version} {cfg.up_to_date ? '(Up to date)' : `(Latest v${cfg.latest_version})`}
						</Badge>
					{:else}
						<Badge>No Profile (Defaults)</Badge>
					{/if}
					<Badge variant={cfg.sync_status === 'synced' ? 'success' : cfg.sync_status === 'error' ? 'destructive' : 'warning'}>
						Sync: {cfg.sync_status}
					</Badge>
					{#if cfg.overrides}
						<Badge variant="default">Overrides active</Badge>
					{/if}
				</div>
			</div>

			{#if locked}
				<div class="rounded border border-warning/40 bg-warning/10 px-3 py-2 text-xs text-foreground">
					Remote overrides are locked by this device's profile. Reinstall the agent with a new profile to modify these settings.
				</div>
			{/if}

			<div class="grid grid-cols-1 lg:grid-cols-2 gap-4 text-xs">
				<AgentConfigFields bind:value={form} compact disabled={locked} />

				<div class="rounded-md bg-background/60 border border-border p-3 space-y-2 text-xs">
					<div class="font-semibold text-foreground">Installation Provenance</div>
					<div class="flex justify-between"><span class="text-muted-foreground">Group</span><span>{cfg.group_name}</span></div>
					<div class="flex justify-between"><span class="text-muted-foreground">Install ID</span><span class="font-mono text-[11px]">{cfg.install_id || 'No installer ID reported'}</span></div>
					<div class="flex justify-between"><span class="text-muted-foreground">Last synced</span><span>{cfg.synced_at || '-'}</span></div>
					{#if cfg.sync_error}
						<div class="text-destructive">{cfg.sync_error}</div>
					{/if}
				</div>
			</div>

			<div class="flex flex-wrap items-center gap-2 pt-1">
				<Button variant="default" onclick={saveOverride} disabled={saving || locked}>Save settings</Button>
				<Button variant="outline" onclick={clearOverrides} disabled={saving || locked || !cfg.overrides}>Clear Overrides</Button>
				<Button variant="secondary" onclick={restartAgent} disabled={!online}>
					<RotateCw class="h-3.5 w-3.5" /> Restart Agent
				</Button>
				{#if status}
					<span class="text-xs text-success">{status}</span>
				{/if}
			</div>
		</div>
	{/if}

	<div class="rounded-md border border-destructive/40 bg-surface p-4 space-y-3">
		<div class="flex items-center gap-2 text-sm font-semibold text-destructive">
			<AlertTriangle class="h-4 w-4" /> Danger Zone
		</div>
		<p class="text-xs text-muted-foreground">Audit logs and historical activity records are always preserved on the server.</p>
		<div class="flex flex-wrap items-center gap-2">
			<Button variant="destructive" onclick={revokeDevice}>
				<ShieldOff class="h-3.5 w-3.5" /> Revoke Device Credential
			</Button>
			<Button variant="destructive" onclick={removeDevice}>
				<Trash2 class="h-3.5 w-3.5" /> Remove Device Record
			</Button>
			<Button variant="destructive" disabled={!online} onclick={uninstallAndWipe}>
				<Trash2 class="h-3.5 w-3.5" /> Uninstall Agent & Wipe
			</Button>
		</div>
		{#if dangerStatus}
			<div class="text-xs text-muted-foreground">{dangerStatus}</div>
		{/if}
	</div>
</div>
