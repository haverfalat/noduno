package protocol

type ProcessDetail struct {
	PID       int32   `json:"pid"`
	PPID      int32   `json:"ppid"`
	Name      string  `json:"name"`
	User      string  `json:"user"`
	CPU       float64 `json:"cpu"`
	MemPct    float32 `json:"mem_pct"`
	MemBytes  uint64  `json:"mem_bytes"`
	DiskRead  uint64  `json:"disk_read"`
	DiskWrite uint64  `json:"disk_write"`
	Exe       string  `json:"exe"`
	Command   string  `json:"command"`
	Started   int64   `json:"started"`
	Critical  bool    `json:"critical"`
}

type ServiceInfo struct {
	Name        string   `json:"name"`
	DisplayName string   `json:"display_name"`
	Status      string   `json:"status"`
	Startup     string   `json:"startup"`
	Description string   `json:"description,omitempty"`
	DependsOn   []string `json:"depends_on,omitempty"`
}

type RegistryValue struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Data string `json:"data"`
}

type RegistryKey struct {
	Path    string          `json:"path"`
	Subkeys []string        `json:"subkeys,omitempty"`
	Values  []RegistryValue `json:"values,omitempty"`
	ModTime int64           `json:"mod_time,omitempty"`
}

type USBDevice struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Vendor     string `json:"vendor,omitempty"`
	Product    string `json:"product,omitempty"`
	Speed      string `json:"speed,omitempty"`
	MountPoint string `json:"mount_point,omitempty"`
	DeviceType string `json:"device_type,omitempty"`
	SizeBytes  uint64 `json:"size_bytes,omitempty"`
}

type OpticalDrive struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	MountPoint  string `json:"mount_point,omitempty"`
	MediaStatus string `json:"media_status"`
	CanEject    bool   `json:"can_eject"`
}

type BatteryInfo struct {
	ACOnline     *bool    `json:"ac_online,omitempty"`
	BatteryWatts *float64 `json:"battery_watts,omitempty"`
	Present      bool     `json:"present"`
	Percent      int      `json:"percent"`
	Charging     bool     `json:"charging"`
	Health       string   `json:"health,omitempty"`
	Cycles       int      `json:"cycles,omitempty"`
	TempC        float64  `json:"temp_c,omitempty"`
}

type SensorReading struct {
	Name  string  `json:"name"`
	TempC float64 `json:"temp_c"`
}

type HardwareInventory struct {
	USB     []USBDevice     `json:"usb,omitempty"`
	Optical []OpticalDrive  `json:"optical,omitempty"`
	Battery *BatteryInfo    `json:"battery,omitempty"`
	Sensors []SensorReading `json:"sensors,omitempty"`
}

type AgentConfig struct {
	HeartbeatSec          int      `json:"heartbeat_sec"`
	MonitorSec            int      `json:"monitor_sec"`
	AllowScreen           bool     `json:"allow_screen"`
	AllowCamera           bool     `json:"allow_camera"`
	AllowAudio            bool     `json:"allow_audio"`
	AllowAudioListen      *bool    `json:"allow_audio_listen,omitempty"`
	AllowAudioTalk        *bool    `json:"allow_audio_talk,omitempty"`
	AllowTerminal         *bool    `json:"allow_terminal,omitempty"`
	AllowFiles            *bool    `json:"allow_files,omitempty"`
	AllowClipboard        *bool    `json:"allow_clipboard,omitempty"`
	AllowRemoteOverride   *bool    `json:"allow_remote_override,omitempty"`
	AppsLogEnabled        bool     `json:"apps_log_enabled,omitempty"`
	AppsMinUsageSec       int      `json:"apps_min_usage_sec,omitempty"`
	DiskLogEnabled        bool     `json:"disk_log_enabled,omitempty"`
	DiskWatchPaths        []string `json:"disk_watch_paths,omitempty"`
	DiskWatchOtherDrives  bool     `json:"disk_watch_other_drives,omitempty"`
	DiskWatchAllFiles     bool     `json:"disk_watch_all_files,omitempty"`
	ScreenshotsEnabled    bool     `json:"screenshots_enabled,omitempty"`
	ScreenshotIntervalSec int      `json:"screenshot_interval_sec,omitempty"`
	ScreenshotSkipIdle    bool     `json:"screenshot_skip_idle,omitempty"`
	LogNetworkEvents      *bool    `json:"log_network_events,omitempty"`
	LogHardwareEvents     *bool    `json:"log_hardware_events,omitempty"`
	LogSystemEvents       *bool    `json:"log_system_events,omitempty"`
	LogSessionEvents      *bool    `json:"log_session_events,omitempty"`
	LogAppEvents          *bool    `json:"log_app_events,omitempty"`
	LogSecurityEvents     *bool    `json:"log_security_events,omitempty"`
	LogPortEvents         *bool    `json:"log_port_events,omitempty"`
	LogOutboundEvents     *bool    `json:"log_outbound_events,omitempty"`
	LogProcessEvents      *bool    `json:"log_process_events,omitempty"`
	LogSoftwareEvents     *bool    `json:"log_software_events,omitempty"`
	LogClipboardEvents    *bool    `json:"log_clipboard_events,omitempty"`
}

type AgentConfigOverride struct {
	HeartbeatSec          *int     `json:"heartbeat_sec,omitempty"`
	MonitorSec            *int     `json:"monitor_sec,omitempty"`
	AllowScreen           *bool    `json:"allow_screen,omitempty"`
	AllowCamera           *bool    `json:"allow_camera,omitempty"`
	AllowAudio            *bool    `json:"allow_audio,omitempty"`
	AllowAudioListen      *bool    `json:"allow_audio_listen,omitempty"`
	AllowAudioTalk        *bool    `json:"allow_audio_talk,omitempty"`
	AllowTerminal         *bool    `json:"allow_terminal,omitempty"`
	AllowFiles            *bool    `json:"allow_files,omitempty"`
	AllowClipboard        *bool    `json:"allow_clipboard,omitempty"`
	AllowRemoteOverride   *bool    `json:"allow_remote_override,omitempty"`
	AppsLogEnabled        *bool    `json:"apps_log_enabled,omitempty"`
	AppsMinUsageSec       *int     `json:"apps_min_usage_sec,omitempty"`
	DiskLogEnabled        *bool    `json:"disk_log_enabled,omitempty"`
	DiskWatchPaths        []string `json:"disk_watch_paths,omitempty"`
	DiskWatchOtherDrives  *bool    `json:"disk_watch_other_drives,omitempty"`
	DiskWatchAllFiles     *bool    `json:"disk_watch_all_files,omitempty"`
	ScreenshotsEnabled    *bool    `json:"screenshots_enabled,omitempty"`
	ScreenshotIntervalSec *int     `json:"screenshot_interval_sec,omitempty"`
	ScreenshotSkipIdle    *bool    `json:"screenshot_skip_idle,omitempty"`
	LogNetworkEvents      *bool    `json:"log_network_events,omitempty"`
	LogHardwareEvents     *bool    `json:"log_hardware_events,omitempty"`
	LogSystemEvents       *bool    `json:"log_system_events,omitempty"`
	LogSessionEvents      *bool    `json:"log_session_events,omitempty"`
	LogAppEvents          *bool    `json:"log_app_events,omitempty"`
	LogSecurityEvents     *bool    `json:"log_security_events,omitempty"`
	LogPortEvents         *bool    `json:"log_port_events,omitempty"`
	LogOutboundEvents     *bool    `json:"log_outbound_events,omitempty"`
	LogProcessEvents      *bool    `json:"log_process_events,omitempty"`
	LogSoftwareEvents     *bool    `json:"log_software_events,omitempty"`
	LogClipboardEvents    *bool    `json:"log_clipboard_events,omitempty"`
}

type PopupRequest struct {
	Title       string   `json:"title"`
	Message     string   `json:"message"`
	Icon        string   `json:"icon,omitempty"`
	Buttons     []string `json:"buttons,omitempty"`
	LinkText    string   `json:"link_text,omitempty"`
	LinkURL     string   `json:"link_url,omitempty"`
	ActionURL   string   `json:"action_url,omitempty"`
	TimeoutSec  int      `json:"timeout_sec,omitempty"`
	InputPrompt bool     `json:"input_prompt,omitempty"`
	AutoOpen    bool     `json:"auto_open,omitempty"`
}

type PopupResult struct {
	Clicked    string `json:"clicked"`
	Input      string `json:"input,omitempty"`
	OpenedLink bool   `json:"opened_link,omitempty"`
}

type UserPreset struct {
	ID      int64  `json:"id"`
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Payload string `json:"payload"`
	Updated string `json:"updated,omitempty"`
}

type SavedCommand struct {
	Command     string `json:"command"`
	Description string `json:"description,omitempty"`
}

type NetConnection struct {
	Proto  string `json:"proto"`
	Local  string `json:"local"`
	Remote string `json:"remote"`
	State  string `json:"state"`
	PID    int32  `json:"pid"`
	Proc   string `json:"proc,omitempty"`
}

type InstalledApp struct {
	Name      string `json:"name"`
	Version   string `json:"version,omitempty"`
	Publisher string `json:"publisher,omitempty"`
	Location  string `json:"location,omitempty"`
}

type StartupItem struct {
	Name    string `json:"name"`
	Command string `json:"command"`
	Scope   string `json:"scope"`
	Enabled bool   `json:"enabled"`
}

type ScheduledTask struct {
	Name     string `json:"name"`
	Schedule string `json:"schedule,omitempty"`
	Status   string `json:"status,omitempty"`
	Command  string `json:"command,omitempty"`
}

type EventLogEntry struct {
	Time    string `json:"time"`
	Level   string `json:"level"`
	Source  string `json:"source"`
	Message string `json:"message"`
}

type SecurityStatus struct {
	Firewall string `json:"firewall"`
	AV       string `json:"av"`
	Updates  string `json:"updates"`
	Details  string `json:"details,omitempty"`
}

type LocationInfo struct {
	Available        bool    `json:"available"`
	Latitude         float64 `json:"latitude,omitempty"`
	Longitude        float64 `json:"longitude,omitempty"`
	AccuracyM        float64 `json:"accuracy_m,omitempty"`
	AltitudeM        float64 `json:"altitude_m,omitempty"`
	SpeedMS          float64 `json:"speed_ms,omitempty"`
	Heading          float64 `json:"heading,omitempty"`
	Timestamp        string  `json:"timestamp,omitempty"`
	Source           string  `json:"source"`
	Provider         string  `json:"provider,omitempty"`
	PermissionStatus string  `json:"permission_status,omitempty"`
	City             string  `json:"city,omitempty"`
	Country          string  `json:"country,omitempty"`
	Error            string  `json:"error,omitempty"`
}

type ClipboardInfo struct {
	Available bool   `json:"available"`
	Format    string `json:"format"`
	Text      string `json:"text,omitempty"`
	ByteSize  int    `json:"byte_size"`
	Truncated bool   `json:"truncated,omitempty"`
	UpdatedAt string `json:"updated_at,omitempty"`
	Error     string `json:"error,omitempty"`
}

type SysMgmtFrame struct {
	ID              string             `json:"id,omitempty"`
	Op              string             `json:"op"`
	PID             int32              `json:"pid,omitempty"`
	Force           bool               `json:"force,omitempty"`
	Service         string             `json:"service,omitempty"`
	Startup         string             `json:"startup,omitempty"`
	Path            string             `json:"path,omitempty"`
	Name            string             `json:"name,omitempty"`
	ValueType       string             `json:"value_type,omitempty"`
	ValueData       string             `json:"value_data,omitempty"`
	Query           string             `json:"query,omitempty"`
	DriveID         string             `json:"drive_id,omitempty"`
	Popup           *PopupRequest      `json:"popup,omitempty"`
	PopupRes        *PopupResult       `json:"popup_res,omitempty"`
	DiagTool        string             `json:"diag_tool,omitempty"`
	DiagTarget      string             `json:"diag_target,omitempty"`
	DiagOutput      string             `json:"diag_output,omitempty"`
	PowerAction     string             `json:"power_action,omitempty"`
	Connections     []NetConnection    `json:"connections,omitempty"`
	Apps            []InstalledApp     `json:"apps,omitempty"`
	StartupList     []StartupItem      `json:"startup_list,omitempty"`
	Tasks           []ScheduledTask    `json:"tasks,omitempty"`
	Logs            []EventLogEntry    `json:"logs,omitempty"`
	Security        *SecurityStatus    `json:"security,omitempty"`
	Location        *LocationInfo      `json:"location,omitempty"`
	Clipboard       *ClipboardInfo     `json:"clipboard,omitempty"`
	ClipText        string             `json:"clip_text,omitempty"`
	Processes       []ProcessDetail    `json:"processes,omitempty"`
	Services        []ServiceInfo      `json:"services,omitempty"`
	Registry        *RegistryKey       `json:"registry,omitempty"`
	RegMatches      []string           `json:"reg_matches,omitempty"`
	ExportText      string             `json:"export_text,omitempty"`
	Hardware        *HardwareInventory `json:"hardware,omitempty"`
	Config          *AgentConfig       `json:"config,omitempty"`
	Lock            *DeviceLockState   `json:"lock,omitempty"`
	Demo            *DemoConfig        `json:"demo,omitempty"`
	DemoFrame       []byte             `json:"demo_frame,omitempty"`
	MediaReq        *MediaPlayRequest  `json:"media_req,omitempty"`
	MediaState      *MediaPlayState    `json:"media_state,omitempty"`
	SnapshotWidth   int                `json:"snapshot_width,omitempty"`
	SnapshotQuality int                `json:"snapshot_quality,omitempty"`
	Error           string             `json:"error,omitempty"`
	OK              bool               `json:"ok,omitempty"`
}

type DemoConfig struct {
	Mode  string `json:"mode"`
	Title string `json:"title,omitempty"`
}

type DeviceLockState struct {
	InternetDisabled bool   `json:"internet_disabled"`
	ScreenLocked     bool   `json:"screen_locked"`
	InputLocked      bool   `json:"input_locked"`
	MonitorOff       bool   `json:"monitor_off"`
	LockMessage      string `json:"lock_message,omitempty"`
}

type MediaPlayRequest struct {
	Broadcast     bool    `json:"broadcast,omitempty"`
	MediaUpload   bool    `json:"media_upload,omitempty"`
	Prepare       bool    `json:"-"`
	Kind          string  `json:"kind,omitempty"`
	Source        string  `json:"source,omitempty"`
	Title         string  `json:"title,omitempty"`
	Mode          string  `json:"mode,omitempty"`
	LockInput     bool    `json:"lock_input,omitempty"`
	KeepOpenAtEnd bool    `json:"keep_open_at_end,omitempty"`
	Loop          bool    `json:"loop,omitempty"`
	Volume        int     `json:"volume,omitempty"`
	Muted         bool    `json:"muted,omitempty"`
	SeekSec       float64 `json:"seek_sec,omitempty"`
	SeekDeltaSec  float64 `json:"seek_delta_sec,omitempty"`
	Controller    string  `json:"controller,omitempty"`
}

type MediaPlayState struct {
	Ready         bool    `json:"ready"`
	Active        bool    `json:"active"`
	Kind          string  `json:"kind,omitempty"`
	Source        string  `json:"source,omitempty"`
	Title         string  `json:"title,omitempty"`
	Mode          string  `json:"mode,omitempty"`
	Playing       bool    `json:"playing"`
	Ended         bool    `json:"ended,omitempty"`
	KeepOpenAtEnd bool    `json:"keep_open_at_end,omitempty"`
	Loop          bool    `json:"loop,omitempty"`
	Volume        int     `json:"volume"`
	Muted         bool    `json:"muted"`
	PositionSec   float64 `json:"position_sec"`
	DurationSec   float64 `json:"duration_sec"`
	Controller    string  `json:"controller,omitempty"`
	Error         string  `json:"error,omitempty"`
}

type PeripheralClaim struct {
	ID             int64  `json:"id"`
	DeviceID       int64  `json:"device_id"`
	PeripheralID   string `json:"peripheral_id"`
	PeripheralName string `json:"peripheral_name"`
	Kind           string `json:"kind"`
	Direction      string `json:"direction"`
	MountPoint     string `json:"mount_point,omitempty"`
	ClaimedBy      string `json:"claimed_by"`
	ClaimedAt      string `json:"claimed_at"`
}
