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
	Status      string   `json:"status"` // "running", "stopped", "failed", "unknown"
	Startup     string   `json:"startup"` // "auto", "manual", "disabled"
	Description string   `json:"description,omitempty"`
	DependsOn   []string `json:"depends_on,omitempty"`
}

type RegistryValue struct {
	Name string `json:"name"`
	Type string `json:"type"` // REG_SZ, REG_DWORD, REG_QWORD, REG_BINARY, REG_MULTI_SZ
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
	MountPoint string `json:"mount_point,omitempty"` // e.g. "D:\\", "/Volumes/USB"
	DeviceType string `json:"device_type,omitempty"` // "storage", "keyboard", "mouse", "audio", "other"
	SizeBytes  uint64 `json:"size_bytes,omitempty"`
}

type OpticalDrive struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	MountPoint  string `json:"mount_point,omitempty"`
	MediaStatus string `json:"media_status"` // "loaded", "empty", "unknown"
	CanEject    bool   `json:"can_eject"`
}

type BatteryInfo struct {
	Present  bool    `json:"present"`
	Percent  int     `json:"percent"`
	Charging bool    `json:"charging"`
	Health   string  `json:"health,omitempty"`
	Cycles   int     `json:"cycles,omitempty"`
	TempC    float64 `json:"temp_c,omitempty"`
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
	HeartbeatSec int  `json:"heartbeat_sec"`
	MonitorSec   int  `json:"monitor_sec"`
	AllowScreen  bool `json:"allow_screen"`
	AllowCamera  bool `json:"allow_camera"`
	AllowAudio   bool `json:"allow_audio"`
}

type PopupRequest struct {
	Title       string   `json:"title"`
	Message     string   `json:"message"`
	Icon        string   `json:"icon,omitempty"` // "info", "warning", "error", "question", "none"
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
	Kind    string `json:"kind"` // "popup" or "command"
	Name    string `json:"name"`
	Payload string `json:"payload"` // JSON string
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
	Source           string  `json:"source"` // "gps", "network", "ip_approximate", "unavailable"
	Provider         string  `json:"provider,omitempty"`
	PermissionStatus string  `json:"permission_status,omitempty"`
	City             string  `json:"city,omitempty"`
	Country          string  `json:"country,omitempty"`
	Error            string  `json:"error,omitempty"`
}

type ClipboardInfo struct {
	Available bool   `json:"available"`
	Format    string `json:"format"` // "text/plain", "empty", "unsupported"
	Text      string `json:"text,omitempty"`
	ByteSize  int    `json:"byte_size"`
	Truncated bool   `json:"truncated,omitempty"`
	UpdatedAt string `json:"updated_at,omitempty"`
	Error     string `json:"error,omitempty"`
}

// SysMgmtFrame is the multiplexed request/response envelope for the "sysmgmt" WebSocket session.
type SysMgmtFrame struct {
	ID         string             `json:"id,omitempty"`
	Op         string             `json:"op"`
	PID        int32              `json:"pid,omitempty"`
	Force      bool               `json:"force,omitempty"`
	Service    string             `json:"service,omitempty"`
	Startup    string             `json:"startup,omitempty"`
	Path       string             `json:"path,omitempty"`
	Name       string             `json:"name,omitempty"`
	ValueType  string             `json:"value_type,omitempty"`
	ValueData  string             `json:"value_data,omitempty"`
	Query      string             `json:"query,omitempty"`
	DriveID    string             `json:"drive_id,omitempty"`
	Popup       *PopupRequest      `json:"popup,omitempty"`
	PopupRes    *PopupResult       `json:"popup_res,omitempty"`
	DiagTool    string             `json:"diag_tool,omitempty"` // "ping", "dns", "traceroute"
	DiagTarget  string             `json:"diag_target,omitempty"`
	DiagOutput  string             `json:"diag_output,omitempty"`
	PowerAction string             `json:"power_action,omitempty"` // "restart", "shutdown", "sleep", "hibernate"
	Connections []NetConnection    `json:"connections,omitempty"`
	Apps        []InstalledApp     `json:"apps,omitempty"`
	StartupList []StartupItem      `json:"startup_list,omitempty"`
	Tasks       []ScheduledTask    `json:"tasks,omitempty"`
	Logs        []EventLogEntry    `json:"logs,omitempty"`
	Security    *SecurityStatus    `json:"security,omitempty"`
	Location    *LocationInfo      `json:"location,omitempty"`
	Clipboard   *ClipboardInfo     `json:"clipboard,omitempty"`
	ClipText    string             `json:"clip_text,omitempty"`
	Processes  []ProcessDetail    `json:"processes,omitempty"`
	Services   []ServiceInfo      `json:"services,omitempty"`
	Registry   *RegistryKey       `json:"registry,omitempty"`
	RegMatches []string           `json:"reg_matches,omitempty"`
	ExportText string             `json:"export_text,omitempty"`
	Hardware   *HardwareInventory `json:"hardware,omitempty"`
	Config     *AgentConfig       `json:"config,omitempty"`
	Lock       *DeviceLockState   `json:"lock,omitempty"`
	Demo       *DemoConfig        `json:"demo,omitempty"`
	DemoFrame  []byte             `json:"demo_frame,omitempty"`
	MediaReq   *MediaPlayRequest  `json:"media_req,omitempty"`
	MediaState *MediaPlayState    `json:"media_state,omitempty"`
	SnapshotWidth   int           `json:"snapshot_width,omitempty"`
	SnapshotQuality int           `json:"snapshot_quality,omitempty"`
	Error      string             `json:"error,omitempty"`
	OK         bool               `json:"ok,omitempty"`
}

// DemoConfig configures a teacher-to-student screen cast (Veyon-style Demo).
type DemoConfig struct {
	Mode  string `json:"mode"` // "fullscreen" or "window"
	Title string `json:"title,omitempty"`
}

// DeviceLockState describes combinable classroom/device restriction toggles.
type DeviceLockState struct {
	InternetDisabled bool   `json:"internet_disabled"`
	ScreenLocked     bool   `json:"screen_locked"`
	InputLocked      bool   `json:"input_locked"`
	MonitorOff       bool   `json:"monitor_off"`
	LockMessage      string `json:"lock_message,omitempty"`
}

// MediaPlayRequest controls the managed remote audio/video player on a device.
type MediaPlayRequest struct {
	Kind          string  `json:"kind,omitempty"`           // "audio" or "video"
	Source        string  `json:"source,omitempty"`         // remote path or http(s) URL
	Title         string  `json:"title,omitempty"`
	Mode          string  `json:"mode,omitempty"`           // "fullscreen_locked", "windowed_locked", "windowed"
	LockInput     bool    `json:"lock_input,omitempty"`
	KeepOpenAtEnd bool    `json:"keep_open_at_end,omitempty"`
	Loop          bool    `json:"loop,omitempty"`
	Volume        int     `json:"volume,omitempty"`         // 0..100
	Muted         bool    `json:"muted,omitempty"`
	SeekSec       float64 `json:"seek_sec,omitempty"`       // absolute seek target in seconds
	SeekDeltaSec  float64 `json:"seek_delta_sec,omitempty"` // relative seek (-10, +10)
	Controller    string  `json:"controller,omitempty"`
}

// MediaPlayState reports the synchronized live playback state of the remote player.
type MediaPlayState struct {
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

// PeripheralClaim tracks exclusive multi-admin claims for USB/storage/input passthrough.
type PeripheralClaim struct {
	ID             int64  `json:"id"`
	DeviceID       int64  `json:"device_id"`
	PeripheralID   string `json:"peripheral_id"`
	PeripheralName string `json:"peripheral_name"`
	Kind           string `json:"kind"`      // "storage", "optical", "input"
	Direction      string `json:"direction"` // "remote_to_local", "local_to_remote"
	MountPoint     string `json:"mount_point,omitempty"`
	ClaimedBy      string `json:"claimed_by"`
	ClaimedAt      string `json:"claimed_at"`
}
