import type { AgentConfig } from '$api/types';

export interface AgentConfigForm {
	heartbeat_sec: number;
	monitor_sec: number;
	allow_screen: boolean;
	allow_camera: boolean;
	allow_audio: boolean;
	allow_audio_listen: boolean;
	allow_audio_talk: boolean;
	allow_terminal: boolean;
	allow_files: boolean;
	allow_clipboard: boolean;
	allow_remote_override: boolean;
	apps_log_enabled: boolean;
	apps_min_usage_sec: number;
	disk_log_enabled: boolean;
	disk_watch_other_drives: boolean;
	disk_watch_all_files: boolean;
	screenshots_enabled: boolean;
	screenshot_interval_sec: number;
	screenshot_skip_idle: boolean;
	log_network_events: boolean;
	log_hardware_events: boolean;
	log_system_events: boolean;
	log_session_events: boolean;
	log_app_events: boolean;
	log_security_events: boolean;
	log_port_events: boolean;
	log_outbound_events: boolean;
	log_process_events: boolean;
	log_software_events: boolean;
	log_clipboard_events: boolean;
}

export function normalizeAgentConfig(src?: Partial<AgentConfig> | null): AgentConfigForm {
	const allowAudio = src?.allow_audio ?? true;
	const listen = src?.allow_audio_listen ?? allowAudio;
	const talk = src?.allow_audio_talk ?? allowAudio;
	return {
		heartbeat_sec: Number(src?.heartbeat_sec) || 5,
		monitor_sec: Number(src?.monitor_sec) || 30,
		allow_screen: src?.allow_screen ?? true,
		allow_camera: src?.allow_camera ?? true,
		allow_audio: listen || talk,
		allow_audio_listen: listen,
		allow_audio_talk: talk,
		allow_terminal: src?.allow_terminal ?? true,
		allow_files: src?.allow_files ?? true,
		allow_clipboard: src?.allow_clipboard ?? true,
		allow_remote_override: src?.allow_remote_override ?? true,
		apps_log_enabled: !!src?.apps_log_enabled,
		apps_min_usage_sec: Number(src?.apps_min_usage_sec ?? 5),
		disk_log_enabled: !!src?.disk_log_enabled,
		disk_watch_other_drives: !!src?.disk_watch_other_drives,
		disk_watch_all_files: !!src?.disk_watch_all_files,
		screenshots_enabled: !!src?.screenshots_enabled,
		screenshot_interval_sec: Number(src?.screenshot_interval_sec ?? 60),
		screenshot_skip_idle: src?.screenshot_skip_idle ?? true,
		log_network_events: src?.log_network_events ?? true,
		log_hardware_events: src?.log_hardware_events ?? true,
		log_system_events: src?.log_system_events ?? true,
		log_session_events: src?.log_session_events ?? true,
		log_app_events: src?.log_app_events ?? true,
		log_security_events: src?.log_security_events ?? true,
		log_port_events: src?.log_port_events ?? true,
		log_outbound_events: src?.log_outbound_events ?? true,
		log_process_events: src?.log_process_events ?? true,
		log_software_events: src?.log_software_events ?? true,
		log_clipboard_events: src?.log_clipboard_events ?? false
	};
}

export function defaultProfileConfig(): AgentConfigForm {
	return normalizeAgentConfig({
		allow_screen: true,
		allow_camera: true,
		allow_audio: true,
		allow_audio_listen: true,
		allow_audio_talk: true,
		allow_terminal: true,
		allow_files: true,
		allow_clipboard: true,
		allow_remote_override: true,
		apps_log_enabled: true,
		disk_log_enabled: true,
		disk_watch_other_drives: false,
		disk_watch_all_files: false,
		screenshots_enabled: false
	});
}

export function toAgentConfigPayload(form: AgentConfigForm): AgentConfig {
	return {
		...form,
		allow_audio: form.allow_audio_listen || form.allow_audio_talk,
		heartbeat_sec: Number(form.heartbeat_sec),
		monitor_sec: Number(form.monitor_sec),
		apps_min_usage_sec: Number(form.apps_min_usage_sec),
		screenshot_interval_sec: Number(form.screenshot_interval_sec)
	};
}
