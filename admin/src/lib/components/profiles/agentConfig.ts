import type { AgentConfig } from '$api/types';

export interface AgentConfigForm {
	heartbeat_sec: number;
	monitor_sec: number;
	allow_screen: boolean;
	allow_camera: boolean;
	allow_audio: boolean;
	apps_log_enabled: boolean;
	apps_min_usage_sec: number;
	disk_log_enabled: boolean;
	disk_watch_other_drives: boolean;
	disk_watch_all_files: boolean;
	screenshots_enabled: boolean;
	screenshot_interval_sec: number;
	screenshot_skip_idle: boolean;
}

export function normalizeAgentConfig(src?: Partial<AgentConfig> | null): AgentConfigForm {
	return {
		heartbeat_sec: Number(src?.heartbeat_sec) || 5,
		monitor_sec: Number(src?.monitor_sec) || 30,
		allow_screen: src?.allow_screen ?? true,
		allow_camera: src?.allow_camera ?? true,
		allow_audio: src?.allow_audio ?? true,
		apps_log_enabled: !!src?.apps_log_enabled,
		apps_min_usage_sec: Number(src?.apps_min_usage_sec ?? 5),
		disk_log_enabled: !!src?.disk_log_enabled,
		disk_watch_other_drives: !!src?.disk_watch_other_drives,
		disk_watch_all_files: !!src?.disk_watch_all_files,
		screenshots_enabled: !!src?.screenshots_enabled,
		screenshot_interval_sec: Number(src?.screenshot_interval_sec ?? 60),
		screenshot_skip_idle: src?.screenshot_skip_idle ?? true
	};
}

export function defaultProfileConfig(): AgentConfigForm {
	return normalizeAgentConfig({
		apps_log_enabled: true,
		disk_log_enabled: true,
		screenshots_enabled: false
	});
}

export function toAgentConfigPayload(form: AgentConfigForm): AgentConfig {
	return {
		...form,
		heartbeat_sec: Number(form.heartbeat_sec),
		monitor_sec: Number(form.monitor_sec),
		apps_min_usage_sec: Number(form.apps_min_usage_sec),
		screenshot_interval_sec: Number(form.screenshot_interval_sec)
	};
}
