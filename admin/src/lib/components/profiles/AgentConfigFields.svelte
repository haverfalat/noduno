<script lang="ts">
	import type { AgentConfigForm } from './agentConfig';
	import Input from '$components/ui/Input.svelte';
	import Switch from '$components/ui/Switch.svelte';
	import Button from '$components/ui/Button.svelte';

	interface Props {
		value: AgentConfigForm;
		title?: string;
		compact?: boolean;
		disabled?: boolean;
	}

	let { value = $bindable(), title = '', compact = false, disabled = false }: Props = $props();

	function setAllEventLogs(on: boolean) {
		value.log_network_events = on;
		value.log_hardware_events = on;
		value.log_system_events = on;
		value.log_session_events = on;
		value.log_app_events = on;
		value.log_security_events = on;
		value.log_port_events = on;
		value.log_outbound_events = on;
		value.log_process_events = on;
		value.log_software_events = on;
		value.log_clipboard_events = on;
	}
</script>

<div class="space-y-3 text-xs">
	<div class="grid grid-cols-2 gap-3">
		<label class="block space-y-1">
			<span class="text-muted-foreground">Heartbeat (sec)</span>
			<Input type="number" bind:value={value.heartbeat_sec} min={2} max={120} {disabled} />
		</label>
		<label class="block space-y-1">
			<span class="text-muted-foreground">Monitoring (sec)</span>
			<Input type="number" bind:value={value.monitor_sec} min={5} max={300} {disabled} />
		</label>
	</div>

	<div class={`${compact ? 'space-y-2.5' : 'rounded-md border border-border bg-background/50 p-3 space-y-2.5'}`}>
		<div class="text-xs font-semibold text-foreground">Sensitive Capabilities</div>
		<div class="grid grid-cols-1 sm:grid-cols-2 gap-2">
			<Switch bind:checked={value.allow_screen} label="Remote Desktop" {disabled} />
			<Switch bind:checked={value.allow_camera} label="Camera Stream" {disabled} />
			<Switch bind:checked={value.allow_audio_listen} label="Audio Listen (Mic / System)" {disabled} />
			<Switch bind:checked={value.allow_audio_talk} label="Audio Talkback / Playback" {disabled} />
			<Switch bind:checked={value.allow_terminal} label="Interactive Terminal" {disabled} />
			<Switch bind:checked={value.allow_files} label="File Manager" {disabled} />
			<Switch bind:checked={value.allow_clipboard} label="Remote Clipboard" {disabled} />
		</div>
		<div class="border-t border-border/60 pt-2 space-y-1">
			<Switch bind:checked={value.allow_remote_override} label="Allow remote config overrides" {disabled} />
			<div class="text-[11px] text-muted-foreground">
				When disabled, settings cannot be changed remotely and require installing a new agent.
			</div>
		</div>
	</div>

	<div class={`${compact ? 'space-y-3' : 'rounded-md border border-border bg-background/50 p-3 space-y-3'}`}>
		{#if title}
			<div class="text-xs font-semibold text-foreground">{title}</div>
		{/if}

		<div class="flex items-center justify-between gap-3">
			<Switch bind:checked={value.apps_log_enabled} label="Application Activity Log" {disabled} />
			<div class="flex items-center gap-1.5 shrink-0">
				<span class="text-[11px] text-muted-foreground">Min usage (s)</span>
				<Input type="number" bind:value={value.apps_min_usage_sec} min={0} max={3600} class="w-20" {disabled} />
			</div>
		</div>

		<div class="space-y-2 border-t border-border/60 pt-2.5">
			<Switch bind:checked={value.disk_log_enabled} label="Disk Activity Log (created, moved, renamed, deleted)" {disabled} />
			{#if value.disk_log_enabled}
				<div class="pl-1 space-y-1.5">
					<Switch bind:checked={value.disk_watch_other_drives} label="Watch other drives (secondary/mounted volumes)" {disabled} />
					<Switch bind:checked={value.disk_watch_all_files} label="Watch everything including system files" {disabled} />
				</div>
			{/if}
		</div>

		<div class="space-y-2 border-t border-border/60 pt-2.5">
			<div class="flex items-center justify-between gap-3">
				<Switch bind:checked={value.screenshots_enabled} label="Screenshot History Log" {disabled} />
				<div class="flex items-center gap-1.5 shrink-0">
					<span class="text-[11px] text-muted-foreground">Interval (s)</span>
					<Input type="number" bind:value={value.screenshot_interval_sec} min={10} max={3600} class="w-20" {disabled} />
				</div>
			</div>
			{#if value.screenshots_enabled}
				<Switch bind:checked={value.screenshot_skip_idle} label="Discard screenshots when user is idle" {disabled} />
			{/if}
		</div>
	</div>

	<div class={`${compact ? 'space-y-2.5' : 'rounded-md border border-border bg-background/50 p-3 space-y-2.5'}`}>
		<div class="flex items-center justify-between gap-2">
			<div class="text-xs font-semibold text-foreground">Event Logging</div>
			<div class="flex items-center gap-1.5">
				<Button type="button" size="sm" variant="secondary" onclick={() => setAllEventLogs(true)} {disabled}>Log All</Button>
				<Button type="button" size="sm" variant="ghost" onclick={() => setAllEventLogs(false)} {disabled}>Log None</Button>
			</div>
		</div>
		<div class="grid grid-cols-1 sm:grid-cols-2 gap-2">
			<Switch bind:checked={value.log_network_events} label="Network (Wi-Fi SSID, Ethernet, VPN, gateway, DNS, proxy, IP)" {disabled} />
			<Switch bind:checked={value.log_hardware_events} label="Hardware (baseline/changes, USB, displays, disk low, SMART, Bluetooth, printers, audio, cameras)" {disabled} />
			<Switch bind:checked={value.log_system_events} label="System (boot, shutdown, sleep/wake, crashes/BSOD/OOM, clock/TZ, CPU/RAM spikes, thermals)" {disabled} />
			<Switch bind:checked={value.log_session_events} label="Sessions (login/logout, lock/unlock, idle/active, SSH/RDP inbound)" {disabled} />
			<Switch bind:checked={value.log_app_events} label="Apps & Browser Tabs (focus/defocus, launch args, tabs, windows)" {disabled} />
			<Switch bind:checked={value.log_security_events} label="Security (services, auth fails, sudo, users, persistence, hosts, SSH keys, Root CA, firewall)" {disabled} />
			<Switch bind:checked={value.log_port_events} label="Listening Ports (TCP/UDP ports opened & closed with process)" {disabled} />
			<Switch bind:checked={value.log_outbound_events} label="Outbound Connections (new remote IP/port per process)" {disabled} />
			<Switch bind:checked={value.log_process_events} label="Processes (launch & exit with cmdline, cwd, exe path, parent, elevated, duration)" {disabled} />
			<Switch bind:checked={value.log_software_events} label="Installed Software (apps & packages installed or removed)" {disabled} />
			<Switch bind:checked={value.log_clipboard_events} label="Clipboard (text copy activity with source app; sensitive)" {disabled} />
		</div>
	</div>
</div>
