export interface Group {
	Name: string;
	Manage: boolean;
}

export interface LiveMetrics {
	cpu_pct: number;
	mem_pct: number;
	disk_pct: number;
	net_rx_bps: number;
	net_tx_bps: number;
	active_procs: number;
	battery_pct: number;
	ac_online?: boolean;
	battery_watts?: number;
	temp_c: number;
	uptime_sec: number;
}

export interface VMInfo {
	detected: boolean;
	vendor?: string;
	signals?: string[];
}

export interface LockState {
	internet_disabled?: boolean;
	screen_locked?: boolean;
	input_locked?: boolean;
	monitor_off?: boolean;
}

export interface VolumeInfo {
	Device: string;
	Mount: string;
	Format: string;
	Label?: string;
	Total: number;
	Used: number;
	Free: number;
}

export interface AudioOutput {
	ID: string;
	Name: string;
	Default: boolean;
	Adjustable: boolean;
	Volume?: number;
	Muted?: boolean;
	Mutable?: boolean;
	Loopback?: boolean;
}

export interface AudioInput {
	ID: string;
	Name: string;
	Default: boolean;
	Available: boolean;
	SampleRate: number;
	Channels: number;
}

export type InputDevice = AudioInput;
export type OutputDevice = AudioOutput;

export interface ProcessInfo {
	PID: number;
	Name: string;
	User: string;
	CPU: number;
	Mem: number;
	Command: string;
}

export interface UserPreset {
	ID: number;
	Kind: string;
	Name: string;
	Payload: string;
}

export interface AudioState {
	Outputs?: AudioOutput[];
	Inputs?: AudioInput[];
	Enabled: boolean;
	Message?: string;
}

export interface DeviceReport {
	System?: string;
	Kernel?: string;
	Model?: string;
	Processor?: string;
	Cores?: number;
	Graphics?: string[];
	Displays?: string[];
	MemoryAvailable?: number;
	SwapTotal?: number;
	SwapUsed?: number;
	BootTime?: number;
	Volumes?: VolumeInfo[];
	Interfaces?: { Name: string; Addresses: string[] }[];
	UserSessions?: { session_id: number; username: string; state: string; active: boolean }[];
	Metrics?: LiveMetrics;
	Audio?: AudioState;
	LockState?: LockState;
	demo_active?: boolean;
	headless?: boolean;
	vm?: VMInfo;
}

export interface Device {
	ID: number;
	Host: string;
	OS: string;
	Arch: string;
	CPUs: number;
	UID: string;
	Username: string;
	Memory: number;
	Version: string;
	Group: string;
	LastSeen: string;
	Online: boolean;
	IP: string;
	manage?: boolean;
	profile_id?: number;
	profile_version?: number;
	profile_name?: string;
	install_id?: string;
	notes?: string;
	config_up_to_date?: boolean;
	Report?: DeviceReport;
}

export interface Inventory {
	Groups: Group[];
	Devices: Device[];
	Accounts?: { Username: string; Admin: boolean }[];
	Grants?: { Username: string; Group: string; Role: string }[];
}

export interface AgentConfig {
	heartbeat_sec: number;
	monitor_sec: number;
	allow_screen: boolean;
	allow_camera: boolean;
	allow_audio: boolean;
	allow_audio_listen?: boolean;
	allow_audio_talk?: boolean;
	allow_terminal?: boolean;
	allow_files?: boolean;
	allow_clipboard?: boolean;
	allow_remote_override?: boolean;
	apps_log_enabled?: boolean;
	apps_min_usage_sec?: number;
	disk_log_enabled?: boolean;
	disk_watch_paths?: string[];
	disk_watch_other_drives?: boolean;
	disk_watch_all_files?: boolean;
	screenshots_enabled?: boolean;
	screenshot_interval_sec?: number;
	screenshot_skip_idle?: boolean;
	log_network_events?: boolean;
	log_hardware_events?: boolean;
	log_system_events?: boolean;
	log_session_events?: boolean;
	log_app_events?: boolean;
	log_security_events?: boolean;
	log_port_events?: boolean;
	log_outbound_events?: boolean;
	log_process_events?: boolean;
	log_software_events?: boolean;
	log_clipboard_events?: boolean;
}

export interface AgentConfigOverride {
	heartbeat_sec?: number;
	monitor_sec?: number;
	allow_screen?: boolean;
	allow_camera?: boolean;
	allow_audio?: boolean;
	allow_audio_listen?: boolean;
	allow_audio_talk?: boolean;
	allow_terminal?: boolean;
	allow_files?: boolean;
	allow_clipboard?: boolean;
	allow_remote_override?: boolean;
	apps_log_enabled?: boolean;
	apps_min_usage_sec?: number;
	disk_log_enabled?: boolean;
	disk_watch_paths?: string[];
	disk_watch_other_drives?: boolean;
	disk_watch_all_files?: boolean;
	screenshots_enabled?: boolean;
	screenshot_interval_sec?: number;
	screenshot_skip_idle?: boolean;
	log_network_events?: boolean;
	log_hardware_events?: boolean;
	log_system_events?: boolean;
	log_session_events?: boolean;
	log_app_events?: boolean;
	log_security_events?: boolean;
	log_port_events?: boolean;
	log_outbound_events?: boolean;
	log_process_events?: boolean;
	log_software_events?: boolean;
	log_clipboard_events?: boolean;
}

export interface AgentProfile {
	id: number;
	group_name: string;
	name: string;
	description?: string;
	version: number;
	settings: AgentConfig;
	device_count: number;
	created_by?: string;
	created_at: string;
	updated_at: string;
	deleted_at?: string;
}

export interface AgentProfileRevision {
	profile_id: number;
	version: number;
	settings: AgentConfig;
	note?: string;
	created_by?: string;
	created_at: string;
}

export interface AgentProfileDevice {
	id: number;
	host: string;
	os: string;
	arch: string;
	online: boolean;
	profile_version: number;
	up_to_date: boolean;
	sync_status: string;
	last_seen: string;
}

export interface AgentProfileDetail {
	profile: AgentProfile;
	revisions: AgentProfileRevision[];
	devices: AgentProfileDevice[];
}

export interface DeviceConfigState {
	device_id: number;
	group_name: string;
	install_id?: string;
	notes?: string;
	profile_id?: number;
	profile_name?: string;
	profile_version?: number;
	latest_version?: number;
	up_to_date: boolean;
	profile_deleted?: boolean;
	profile_settings?: AgentConfig;
	overrides?: AgentConfigOverride;
	effective: AgentConfig;
	applied?: AgentConfig;
	sync_status: string;
	sync_error?: string;
	synced_at?: string;
}

export interface ActivityLogGroup {
	date: string;
	count: number;
	size_bytes?: number;
}

export interface AppActivityEntry {
	id: number;
	app_name: string;
	window_title: string;
	started_at: string;
	duration_s: number;
	username: string;
	log_date: string;
}

export interface DiskActivityEntry {
	id: number;
	event_time: string;
	event_type: 'created' | 'modified' | 'moved' | 'renamed' | 'deleted';
	username: string;
	path1: string;
	path2?: string;
	log_date: string;
}

export interface ScreenshotEntry {
	id: number;
	captured_at: string;
	size_bytes: number;
	log_date: string;
}

export interface ActivityTimeline {
	at: string;
	window_s: number;
	apps: AppActivityEntry[];
	disk: DiskActivityEntry[];
	screenshots: ScreenshotEntry[];
}

export interface AuditEvent {
	id: number;
	at: string;
	username: string;
	device: number;
	device_host?: string;
	device_group?: string;
	device_ip?: string;
	action: string;
	session?: string;
	result: string;
	error?: string;
	category: string;
	severity: string;
	request_id?: string;
	trace_id?: string;
	duration_ms?: number;
	metadata?: string;
	record_hash?: string;
	prev_hash?: string;
}

export interface ReleaseInfo {
	kind?: string;
	os: string;
	arch: string;
	version: string;
	sha256: string;
	size: number;
	updated: string;
}

export interface ScheduledJob {
	id: number;
	name: string;
	description?: string;
	action_id: string;
	target_group: string;
	schedule_type: string;
	schedule_expr: string;
	status: string;
	run_count: number;
	next_run_at?: string;
	last_run_at?: string;
}
