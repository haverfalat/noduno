package actions

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"noduno/internal/capabilities"
	"noduno/internal/configuration"
	apperrors "noduno/internal/errors"
	"noduno/internal/events"
	"noduno/internal/permissions"
	"noduno/internal/protocol"
)

// RiskLevel classifies the operational impact of an action.
type RiskLevel string

const (
	RiskLow      RiskLevel = "low"
	RiskMedium   RiskLevel = "medium"
	RiskHigh     RiskLevel = "high"
	RiskCritical RiskLevel = "critical"
)

// ParamKind defines canonical parameter input types for form generation and validation.
type ParamKind string

const (
	ParamText      ParamKind = "text"
	ParamMultiline ParamKind = "multiline"
	ParamInt       ParamKind = "int"
	ParamBool      ParamKind = "check"
	ParamSelect    ParamKind = "select"
	ParamFile      ParamKind = "file"
	ParamFolder    ParamKind = "folder"
)

// ParamDef is the single canonical definition for an action parameter.
type ParamDef struct {
	Key         string    `json:"key"`
	Label       string    `json:"label"`
	Kind        ParamKind `json:"kind"`
	Default     string    `json:"default,omitempty"`
	Placeholder string    `json:"placeholder,omitempty"`
	Options     []string  `json:"options,omitempty"`
	Required    bool      `json:"required,omitempty"`
	Min         *int      `json:"min,omitempty"`
	Max         *int      `json:"max,omitempty"`
	Sensitive   bool      `json:"sensitive,omitempty"`
}

// ActionDef is the single canonical definition for every operational action in Noduno.
// API, Admin Console, Bulk Engine, Scheduler, and Agent all consume this catalog.
type ActionDef struct {
	ID                 string        `json:"id"`
	Name               string        `json:"name"`
	Description        string        `json:"description"`
	Category           string        `json:"category"`
	Version            int           `json:"version"`
	Params             []ParamDef    `json:"params,omitempty"`
	RequiredPermission string        `json:"required_permission"`
	RequiredCapability string        `json:"required_capability,omitempty"`
	SupportedOS        []string      `json:"supported_os,omitempty"`
	RequireOnline      bool          `json:"require_online,omitempty"`
	RequireManage      bool          `json:"require_manage,omitempty"`
	Risk               RiskLevel     `json:"risk"`
	Destructive        bool          `json:"destructive,omitempty"`
	Reversible         bool          `json:"reversible,omitempty"`
	ConfirmRequired    bool          `json:"confirm_required,omitempty"`
	TimeoutSeconds     int           `json:"timeout_seconds"`
	Retries            int           `json:"retries,omitempty"`
	BulkEligible       bool          `json:"bulk_eligible"`
	ScheduleEligible   bool          `json:"schedule_eligible"`
	AuditCategory      string        `json:"audit_category"`
}

// Timeout returns the action timeout as a time.Duration.
func (a ActionDef) Timeout() time.Duration {
	if a.TimeoutSeconds <= 0 {
		return 30 * time.Second
	}
	return time.Duration(a.TimeoutSeconds) * time.Second
}

// NotificationTemplates holds canonical reusable popup templates shared by Admin UI and Scheduler.
var NotificationTemplates = map[string]protocol.PopupRequest{
	"Maintenance starting": {
		Title: "Scheduled Maintenance Starting", Message: "IT maintenance is starting on this computer. Please save your work.",
		Icon: "warning", Buttons: []string{"OK", "Need 5 Minutes"}, TimeoutSec: 60,
	},
	"Maintenance completed": {
		Title: "Maintenance Completed", Message: "Scheduled IT maintenance has finished. You may continue working normally.",
		Icon: "info", Buttons: []string{"OK"}, TimeoutSec: 30,
	},
	"Important system notice": {
		Title: "Important System Notice", Message: "Please review this important announcement from IT Administration.",
		Icon: "info", Buttons: []string{"Acknowledge"},
	},
	"Restart required": {
		Title: "Restart Required", Message: "Security updates have been installed. Please save your work and restart this computer.",
		Icon: "warning", Buttons: []string{"OK", "Remind Later"},
	},
	"Storage space warning": {
		Title: "Low Storage Space", Message: "Available disk space on this computer is critically low. Please remove unneeded files or contact IT.",
		Icon: "error", Buttons: []string{"OK"},
	},
}

func intPtr(v int) *int { return &v }

var allOS = []string{"darwin", "linux", "windows", "android"}

var catalog = []ActionDef{
	// Commands / Scripts
	{
		ID: "term.run", Name: "Run Command / Script", Category: "Commands", Version: 1,
		Description:        "Execute a single or multiline shell command across selected devices and collect output.",
		RequiredPermission: permissions.PermTerminalExecute, RequiredCapability: capabilities.CapTerminal,
		SupportedOS: allOS, RequireOnline: true, RequireManage: true,
		Risk: RiskHigh, ConfirmRequired: true, TimeoutSeconds: 60,
		BulkEligible: true, ScheduleEligible: true, AuditCategory: events.CatSysMgmt,
		Params: []ParamDef{
			{Key: "command", Label: "Command / Script", Kind: ParamMultiline, Placeholder: "Enter command or multiline script…", Required: true},
			{Key: "user", Label: "Execution Account (blank=default)", Kind: ParamText},
			{Key: "elevated", Label: "Run Elevated", Kind: ParamBool, Default: "false"},
		},
	},

	// Notifications & Alerts
	{
		ID: "notify.popup", Name: "Send Alert / Popup Notification", Category: "Notifications", Version: 1,
		Description:        "Display a native interactive alert dialog on selected devices and track acknowledgement.",
		RequiredPermission: permissions.PermNotificationsSend, RequiredCapability: capabilities.CapSysMgmt,
		SupportedOS: allOS, RequireOnline: true, RequireManage: true,
		Risk: RiskLow, TimeoutSeconds: 180,
		BulkEligible: true, ScheduleEligible: true, AuditCategory: events.CatNotifications,
		Params: []ParamDef{
			{Key: "template", Label: "Template", Kind: ParamSelect, Default: "Custom", Options: []string{"Custom", "Maintenance starting", "Maintenance completed", "Important system notice", "Restart required", "Storage space warning"}},
			{Key: "title", Label: "Title", Kind: ParamText, Default: "IT Notice", Required: true},
			{Key: "message", Label: "Message", Kind: ParamMultiline, Placeholder: "Message to display on target devices…", Required: true},
			{Key: "icon", Label: "Severity / Icon", Kind: ParamSelect, Default: "info", Options: []string{"info", "warning", "error", "question", "none"}},
			{Key: "buttons", Label: "Buttons (comma-separated)", Kind: ParamText, Default: "OK"},
			{Key: "link_text", Label: "Link Label (optional)", Kind: ParamText},
			{Key: "link_url", Label: "Link URL (optional)", Kind: ParamText, Placeholder: "https://..."},
			{Key: "timeout", Label: "Auto-close Timeout (sec, 0=none)", Kind: ParamInt, Default: "0", Min: intPtr(0), Max: intPtr(3600)},
			{Key: "input_prompt", Label: "Request text reply from user", Kind: ParamBool, Default: "false"},
		},
	},

	// System Operations
	{
		ID: "sys.info", Name: "Collect System & Resource Snapshot", Category: "System", Version: 1,
		Description:        "Collect OS, hardware, uptime, CPU, RAM, and disk summary from selected devices.",
		RequiredPermission: permissions.PermDevicesView,
		SupportedOS: allOS, Risk: RiskLow, TimeoutSeconds: 10,
		BulkEligible: true, ScheduleEligible: true, AuditCategory: events.CatSysMgmt,
	},
	{
		ID: "sys.hardware", Name: "Collect Hardware & Peripheral Info", Category: "System", Version: 1,
		Description:        "Discover USB devices, optical drives, battery status, and temperature sensors.",
		RequiredPermission: permissions.PermHardwareManage, RequiredCapability: capabilities.CapSysMgmt,
		SupportedOS: allOS, RequireOnline: true, Risk: RiskLow, TimeoutSeconds: 20,
		BulkEligible: true, ScheduleEligible: true, AuditCategory: events.CatSysMgmt,
	},
	{
		ID: "sys.eject", Name: "Eject Optical Drives", Category: "System", Version: 1,
		Description:        "Eject optical drive trays on selected devices where supported.",
		RequiredPermission: permissions.PermHardwareManage, RequiredCapability: capabilities.CapSysMgmt,
		SupportedOS: allOS, RequireOnline: true, RequireManage: true, Risk: RiskLow, TimeoutSeconds: 15,
		BulkEligible: true, ScheduleEligible: true, AuditCategory: events.CatSysMgmt,
	},
	{
		ID: "sys.sleep", Name: "Sleep Devices", Category: "System", Version: 1,
		Description:        "Put selected devices into sleep mode.",
		RequiredPermission: permissions.PermDevicesPower, RequiredCapability: capabilities.CapSysMgmt,
		SupportedOS: allOS, RequireOnline: true, RequireManage: true,
		Risk: RiskHigh, Destructive: true, ConfirmRequired: true, TimeoutSeconds: 15,
		BulkEligible: true, ScheduleEligible: true, AuditCategory: events.CatSysMgmt,
	},
	{
		ID: "sys.reboot", Name: "Reboot Devices", Category: "System", Version: 1,
		Description:        "Restart selected devices immediately. Active user sessions will be interrupted.",
		RequiredPermission: permissions.PermDevicesPower, RequiredCapability: capabilities.CapSysMgmt,
		SupportedOS: allOS, RequireOnline: true, RequireManage: true,
		Risk: RiskCritical, Destructive: true, ConfirmRequired: true, TimeoutSeconds: 15,
		BulkEligible: true, ScheduleEligible: true, AuditCategory: events.CatSysMgmt,
	},
	{
		ID: "sys.shutdown", Name: "Shut Down Devices", Category: "System", Version: 1,
		Description:        "Power off selected devices. Devices will remain offline until turned back on.",
		RequiredPermission: permissions.PermDevicesPower, RequiredCapability: capabilities.CapSysMgmt,
		SupportedOS: allOS, RequireOnline: true, RequireManage: true,
		Risk: RiskCritical, Destructive: true, ConfirmRequired: true, TimeoutSeconds: 15,
		BulkEligible: true, ScheduleEligible: true, AuditCategory: events.CatSysMgmt,
	},
	{
		ID: "device.restrict", Name: "Device Restrictions", Category: "System", Version: 1,
		Description:        "Combine internet lock (preserving Noduno API), fullscreen lock overlay, local input lock, and monitor disable.",
		RequiredPermission: permissions.PermDevicesManage, RequiredCapability: capabilities.CapSysMgmt,
		SupportedOS: allOS, RequireOnline: true, RequireManage: true,
		Risk: RiskMedium, TimeoutSeconds: 20,
		BulkEligible: true, ScheduleEligible: true, AuditCategory: events.CatSysMgmt,
		Params: []ParamDef{
			{Key: "internet_disabled", Label: "Disable Internet (keep Noduno API)", Kind: ParamBool, Default: "false"},
			{Key: "screen_locked", Label: "Lock Screen Overlay", Kind: ParamBool, Default: "false"},
			{Key: "input_locked", Label: "Lock Keyboard & Mouse Input", Kind: ParamBool, Default: "false"},
			{Key: "monitor_off", Label: "Turn Off Monitor", Kind: ParamBool, Default: "false"},
			{Key: "lock_message", Label: "Lock Screen Message (optional)", Kind: ParamText, Placeholder: "This computer is locked by the administrator."},
		},
	},
	{
		ID: "device.demo.stop", Name: "Stop Screen Cast", Category: "System", Version: 1,
		Description:        "Stop any active screen broadcast on selected devices.",
		RequiredPermission: permissions.PermDevicesManage, RequiredCapability: capabilities.CapSysMgmt,
		SupportedOS: allOS, RequireOnline: true, RequireManage: true,
		Risk: RiskLow, TimeoutSeconds: 15,
		BulkEligible: true, ScheduleEligible: true, AuditCategory: events.CatSysMgmt,
	},
	{
		ID: "web.open", Name: "Open Website URL", Category: "Notifications", Version: 1,
		Description:        "Open a web URL on selected devices (immediately or with a user prompt).",
		RequiredPermission: permissions.PermNotificationsSend, RequiredCapability: capabilities.CapSysMgmt,
		SupportedOS: allOS, RequireOnline: true, RequireManage: true,
		Risk: RiskLow, TimeoutSeconds: 30,
		BulkEligible: true, ScheduleEligible: true, AuditCategory: events.CatNotifications,
		Params: []ParamDef{
			{Key: "url", Label: "Website URL", Kind: ParamText, Placeholder: "https://example.com", Required: true},
			{Key: "title", Label: "Prompt Title (optional)", Kind: ParamText, Default: "Open Website"},
			{Key: "auto_open", Label: "Open immediately without prompt", Kind: ParamBool, Default: "true"},
		},
	},
	{
		ID: "media.play", Name: "Play Audio / Video on Devices", Category: "Media", Version: 1,
		Description:        "Play an audio or video file/URL across selected devices with admin-controlled playback.",
		RequiredPermission: permissions.PermDevicesManage, RequiredCapability: capabilities.CapSysMgmt,
		SupportedOS: allOS, RequireOnline: true, RequireManage: true,
		Risk: RiskLow, TimeoutSeconds: 45,
		BulkEligible: true, ScheduleEligible: true, AuditCategory: events.CatSysMgmt,
		Params: []ParamDef{
			{Key: "source", Label: "Remote Path or URL", Kind: ParamText, Placeholder: "C:\\Media\\clip.mp4 or https://...", Required: true},
			{Key: "kind", Label: "Media Type", Kind: ParamSelect, Default: "video", Options: []string{"video", "audio"}},
			{Key: "mode", Label: "Window Mode", Kind: ParamSelect, Default: "fullscreen_locked", Options: []string{"fullscreen_locked", "windowed_locked", "windowed"}},
			{Key: "keep_open", Label: "Keep open at end (admin closes)", Kind: ParamBool, Default: "true"},
			{Key: "loop", Label: "Loop playback", Kind: ParamBool, Default: "false"},
			{Key: "volume", Label: "Volume (0-100)", Kind: ParamInt, Default: "80", Min: intPtr(0), Max: intPtr(100)},
		},
	},
	{
		ID: "media.stop", Name: "Stop Remote Media Player", Category: "Media", Version: 1,
		Description:        "Stop and close the managed media player on selected devices.",
		RequiredPermission: permissions.PermDevicesManage, RequiredCapability: capabilities.CapSysMgmt,
		SupportedOS: allOS, RequireOnline: true, RequireManage: true,
		Risk: RiskLow, TimeoutSeconds: 15,
		BulkEligible: true, ScheduleEligible: true, AuditCategory: events.CatSysMgmt,
	},
	{
		ID: "media.pause", Name: "Pause Remote Media Player", Category: "Media", Version: 1,
		Description:        "Pause active media playback across selected devices.",
		RequiredPermission: permissions.PermDevicesManage, RequiredCapability: capabilities.CapSysMgmt,
		SupportedOS: allOS, RequireOnline: true, RequireManage: true,
		Risk: RiskLow, TimeoutSeconds: 15,
		BulkEligible: true, ScheduleEligible: true, AuditCategory: events.CatSysMgmt,
	},
	{
		ID: "media.resume", Name: "Resume Remote Media Player", Category: "Media", Version: 1,
		Description:        "Resume paused media playback across selected devices.",
		RequiredPermission: permissions.PermDevicesManage, RequiredCapability: capabilities.CapSysMgmt,
		SupportedOS: allOS, RequireOnline: true, RequireManage: true,
		Risk: RiskLow, TimeoutSeconds: 15,
		BulkEligible: true, ScheduleEligible: true, AuditCategory: events.CatSysMgmt,
	},

	// Service Management
	{
		ID: "svc.list", Name: "List Services Summary", Category: "Services", Version: 1,
		Description:        "Check running and failed service counts across selected devices.",
		RequiredPermission: permissions.PermServicesView, RequiredCapability: capabilities.CapSysMgmt,
		SupportedOS: allOS, RequireOnline: true, Risk: RiskLow, TimeoutSeconds: 20,
		BulkEligible: true, ScheduleEligible: true, AuditCategory: events.CatSysMgmt,
	},
	{
		ID: "svc.restart", Name: "Restart Service", Category: "Services", Version: 1,
		Description:        "Restart a named service across selected devices.",
		RequiredPermission: permissions.PermServicesManage, RequiredCapability: capabilities.CapSysMgmt,
		SupportedOS: allOS, RequireOnline: true, RequireManage: true, Risk: RiskMedium, TimeoutSeconds: 20, Retries: 1,
		BulkEligible: true, ScheduleEligible: true, AuditCategory: events.CatSysMgmt,
		Params: []ParamDef{{Key: "service", Label: "Service Name", Kind: ParamText, Required: true}},
	},
	{
		ID: "svc.start", Name: "Start Service", Category: "Services", Version: 1,
		Description:        "Start a named service across selected devices.",
		RequiredPermission: permissions.PermServicesManage, RequiredCapability: capabilities.CapSysMgmt,
		SupportedOS: allOS, RequireOnline: true, RequireManage: true, Risk: RiskMedium, TimeoutSeconds: 20,
		BulkEligible: true, ScheduleEligible: true, AuditCategory: events.CatSysMgmt,
		Params: []ParamDef{{Key: "service", Label: "Service Name", Kind: ParamText, Required: true}},
	},
	{
		ID: "svc.stop", Name: "Stop Service", Category: "Services", Version: 1,
		Description:        "Stop a named service across selected devices.",
		RequiredPermission: permissions.PermServicesManage, RequiredCapability: capabilities.CapSysMgmt,
		SupportedOS: allOS, RequireOnline: true, RequireManage: true,
		Risk: RiskHigh, Destructive: true, ConfirmRequired: true, TimeoutSeconds: 20,
		BulkEligible: true, ScheduleEligible: true, AuditCategory: events.CatSysMgmt,
		Params: []ParamDef{{Key: "service", Label: "Service Name", Kind: ParamText, Required: true}},
	},
	{
		ID: "svc.startup", Name: "Configure Service Startup", Category: "Services", Version: 1,
		Description:        "Set service startup mode (auto, manual, disabled) across selected devices.",
		RequiredPermission: permissions.PermServicesManage, RequiredCapability: capabilities.CapSysMgmt,
		SupportedOS: allOS, RequireOnline: true, RequireManage: true, Risk: RiskMedium, TimeoutSeconds: 20,
		BulkEligible: true, ScheduleEligible: true, AuditCategory: events.CatSysMgmt,
		Params: []ParamDef{
			{Key: "service", Label: "Service Name", Kind: ParamText, Required: true},
			{Key: "startup", Label: "Startup Mode", Kind: ParamSelect, Default: "auto", Options: []string{"auto", "manual", "disabled"}, Required: true},
		},
	},

	// Process Management
	{
		ID: "proc.search", Name: "Search Running Processes", Category: "Processes", Version: 1,
		Description:        "Find running processes matching a name substring across selected devices.",
		RequiredPermission: permissions.PermProcessesView, RequiredCapability: capabilities.CapSysMgmt,
		SupportedOS: allOS, RequireOnline: true, Risk: RiskLow, TimeoutSeconds: 20,
		BulkEligible: true, ScheduleEligible: true, AuditCategory: events.CatSysMgmt,
		Params: []ParamDef{{Key: "query", Label: "Process Name Filter", Kind: ParamText, Required: true}},
	},
	{
		ID: "proc.kill_name", Name: "Terminate Processes by Name", Category: "Processes", Version: 1,
		Description:        "Terminate all non-critical processes whose exact name matches on selected devices.",
		RequiredPermission: permissions.PermProcessesTerminate, RequiredCapability: capabilities.CapSysMgmt,
		SupportedOS: allOS, RequireOnline: true, RequireManage: true,
		Risk: RiskHigh, Destructive: true, ConfirmRequired: true, TimeoutSeconds: 20,
		BulkEligible: true, ScheduleEligible: true, AuditCategory: events.CatSysMgmt,
		Params: []ParamDef{
			{Key: "name", Label: "Exact Process Name", Kind: ParamText, Required: true},
			{Key: "force", Label: "Force kill (SIGKILL)", Kind: ParamBool, Default: "false"},
		},
	},

	// Network & Diagnostics
	{
		ID: "diag.ping", Name: "Network Ping Check", Category: "Diagnostics", Version: 1,
		Description:        "Run ping connectivity test from selected devices.",
		RequiredPermission: permissions.PermMonitoringView, RequiredCapability: capabilities.CapSysMgmt,
		SupportedOS: allOS, RequireOnline: true, Risk: RiskLow, TimeoutSeconds: 25,
		BulkEligible: true, ScheduleEligible: true, AuditCategory: events.CatSysMgmt,
		Params: []ParamDef{{Key: "target", Label: "Host / IP", Kind: ParamText, Default: "1.1.1.1", Required: true}},
	},
	{
		ID: "diag.dns", Name: "DNS Lookup Check", Category: "Diagnostics", Version: 1,
		Description:        "Resolve a hostname from selected devices.",
		RequiredPermission: permissions.PermMonitoringView, RequiredCapability: capabilities.CapSysMgmt,
		SupportedOS: allOS, RequireOnline: true, Risk: RiskLow, TimeoutSeconds: 15,
		BulkEligible: true, ScheduleEligible: true, AuditCategory: events.CatSysMgmt,
		Params: []ParamDef{{Key: "target", Label: "Hostname", Kind: ParamText, Default: "google.com", Required: true}},
	},
	{
		ID: "diag.traceroute", Name: "Network Traceroute", Category: "Diagnostics", Version: 1,
		Description:        "Run traceroute from selected devices to a host or IP.",
		RequiredPermission: permissions.PermMonitoringView, RequiredCapability: capabilities.CapSysMgmt,
		SupportedOS: allOS, RequireOnline: true, Risk: RiskLow, TimeoutSeconds: 30,
		BulkEligible: true, ScheduleEligible: true, AuditCategory: events.CatSysMgmt,
		Params: []ParamDef{{Key: "target", Label: "Host / IP", Kind: ParamText, Default: "1.1.1.1", Required: true}},
	},
	{
		ID: "diag.security", Name: "Check Security Status", Category: "Diagnostics", Version: 1,
		Description:        "Inspect firewall, endpoint protection, and update posture across selected devices.",
		RequiredPermission: permissions.PermMonitoringView, RequiredCapability: capabilities.CapSysMgmt,
		SupportedOS: allOS, RequireOnline: true, Risk: RiskLow, TimeoutSeconds: 20,
		BulkEligible: true, ScheduleEligible: true, AuditCategory: events.CatSysMgmt,
	},
	{
		ID: "diag.conns", Name: "Collect Active Connections", Category: "Diagnostics", Version: 1,
		Description:        "Retrieve active TCP/UDP network connections across selected devices.",
		RequiredPermission: permissions.PermMonitoringView, RequiredCapability: capabilities.CapSysMgmt,
		SupportedOS: allOS, RequireOnline: true, Risk: RiskLow, TimeoutSeconds: 20,
		BulkEligible: true, ScheduleEligible: true, AuditCategory: events.CatSysMgmt,
	},
	{
		ID: "diag.logs", Name: "Collect Recent Event Logs", Category: "Diagnostics", Version: 1,
		Description:        "Fetch recent OS event logs from selected devices.",
		RequiredPermission: permissions.PermMonitoringView, RequiredCapability: capabilities.CapSysMgmt,
		SupportedOS: allOS, RequireOnline: true, Risk: RiskLow, TimeoutSeconds: 25,
		BulkEligible: true, ScheduleEligible: true, AuditCategory: events.CatSysMgmt,
	},

	// Software Inventory
	{
		ID: "sw.apps", Name: "Scan Installed Software", Category: "Software", Version: 1,
		Description:        "Collect installed application inventory across selected devices.",
		RequiredPermission: permissions.PermDevicesView, RequiredCapability: capabilities.CapSysMgmt,
		SupportedOS: allOS, RequireOnline: true, Risk: RiskLow, TimeoutSeconds: 25,
		BulkEligible: true, ScheduleEligible: true, AuditCategory: events.CatSysMgmt,
	},

	// Files
	{
		ID: "files.upload", Name: "Upload File to Devices", Category: "Files", Version: 1,
		Description:        "Upload a local file to a destination directory on all selected devices (chunked with resume).",
		RequiredPermission: permissions.PermFilesUpload, RequiredCapability: capabilities.CapFiles,
		SupportedOS: allOS, RequireOnline: true, RequireManage: true, Risk: RiskMedium, TimeoutSeconds: 300, Retries: 1,
		BulkEligible: true, ScheduleEligible: false, AuditCategory: events.CatFiles,
		Params: []ParamDef{
			{Key: "local", Label: "Local File", Kind: ParamFile, Placeholder: "Select local file to upload…", Required: true},
			{Key: "dest_dir", Label: "Remote Destination Directory", Kind: ParamText, Placeholder: "/tmp or C:\\Temp", Required: true},
		},
	},
	{
		ID: "files.download", Name: "Download File from Devices", Category: "Files", Version: 1,
		Description:        "Download a remote file from each selected device into a local folder (<host>_<filename>).",
		RequiredPermission: permissions.PermFilesDownload, RequiredCapability: capabilities.CapFiles,
		SupportedOS: allOS, RequireOnline: true, Risk: RiskMedium, TimeoutSeconds: 300, Retries: 1,
		BulkEligible: true, ScheduleEligible: false, AuditCategory: events.CatFiles,
		Params: []ParamDef{
			{Key: "remote", Label: "Remote File Path", Kind: ParamText, Placeholder: "/etc/hosts or C:\\Windows\\win.ini", Required: true},
			{Key: "local_dir", Label: "Local Save Folder", Kind: ParamFolder, Placeholder: "Select local destination folder…", Required: true},
		},
	},
	{
		ID: "files.list", Name: "List Remote Directory", Category: "Files", Version: 1,
		Description:        "Retrieve directory listing from selected devices.",
		RequiredPermission: permissions.PermFilesView, RequiredCapability: capabilities.CapFiles,
		SupportedOS: allOS, RequireOnline: true, Risk: RiskLow, TimeoutSeconds: 20,
		BulkEligible: true, ScheduleEligible: true, AuditCategory: events.CatFiles,
		Params: []ParamDef{{Key: "path", Label: "Directory Path (blank=roots)", Kind: ParamText}},
	},
	{
		ID: "files.copy", Name: "Copy File / Folder", Category: "Files", Version: 1,
		Description:        "Copy a remote file or folder to a destination path across selected devices.",
		RequiredPermission: permissions.PermFilesUpload, RequiredCapability: capabilities.CapFiles,
		SupportedOS: allOS, RequireOnline: true, RequireManage: true, Risk: RiskMedium, TimeoutSeconds: 30,
		BulkEligible: true, ScheduleEligible: true, AuditCategory: events.CatFiles,
		Params: []ParamDef{
			{Key: "src", Label: "Source Path", Kind: ParamText, Required: true},
			{Key: "dst", Label: "Destination Path", Kind: ParamText, Required: true},
		},
	},
	{
		ID: "files.move", Name: "Move / Rename File or Folder", Category: "Files", Version: 1,
		Description:        "Move or rename a remote file or folder across selected devices.",
		RequiredPermission: permissions.PermFilesUpload, RequiredCapability: capabilities.CapFiles,
		SupportedOS: allOS, RequireOnline: true, RequireManage: true, Risk: RiskMedium, TimeoutSeconds: 20,
		BulkEligible: true, ScheduleEligible: true, AuditCategory: events.CatFiles,
		Params: []ParamDef{
			{Key: "src", Label: "Source Path", Kind: ParamText, Required: true},
			{Key: "dst", Label: "Destination Path", Kind: ParamText, Required: true},
		},
	},
	{
		ID: "files.mkdir", Name: "Create Directory", Category: "Files", Version: 1,
		Description:        "Create a directory on selected devices.",
		RequiredPermission: permissions.PermFilesUpload, RequiredCapability: capabilities.CapFiles,
		SupportedOS: allOS, RequireOnline: true, RequireManage: true, Risk: RiskLow, TimeoutSeconds: 15,
		BulkEligible: true, ScheduleEligible: true, AuditCategory: events.CatFiles,
		Params: []ParamDef{{Key: "path", Label: "Full Directory Path", Kind: ParamText, Required: true}},
	},
	{
		ID: "files.delete", Name: "Delete File / Folder", Category: "Files", Version: 1,
		Description:        "Permanently delete a path on selected devices.",
		RequiredPermission: permissions.PermFilesDelete, RequiredCapability: capabilities.CapFiles,
		SupportedOS: allOS, RequireOnline: true, RequireManage: true,
		Risk: RiskCritical, Destructive: true, ConfirmRequired: true, TimeoutSeconds: 20,
		BulkEligible: true, ScheduleEligible: true, AuditCategory: events.CatFiles,
		Params: []ParamDef{{Key: "path", Label: "Full Path to Delete", Kind: ParamText, Required: true}},
	},

	// Configuration
	{
		ID: "cfg.agent", Name: "Apply Agent Configuration Profile", Category: "Configuration", Version: 1,
		Description:        "Synchronize heartbeat and monitoring intervals across selected devices.",
		RequiredPermission: permissions.PermDevicesManage, RequiredCapability: capabilities.CapSysMgmt,
		SupportedOS: allOS, RequireOnline: true, RequireManage: true, Risk: RiskMedium, TimeoutSeconds: 15,
		BulkEligible: true, ScheduleEligible: true, AuditCategory: events.CatAgent,
		Params: []ParamDef{
			{Key: "heartbeat", Label: "Heartbeat Interval (s)", Kind: ParamInt, Default: strconv.Itoa(configuration.DefaultHeartbeatSec), Required: true, Min: intPtr(configuration.MinHeartbeatSec), Max: intPtr(configuration.MaxHeartbeatSec)},
			{Key: "monitor", Label: "Monitoring Interval (s)", Kind: ParamInt, Default: strconv.Itoa(configuration.DefaultMonitorSec), Required: true, Min: intPtr(configuration.MinMonitorSec), Max: intPtr(configuration.MaxMonitorSec)},
		},
	},

	// Agent Management
	{
		ID: "agent.restart", Name: "Restart Agent", Category: "Agent", Version: 1,
		Description:        "Gracefully restart the Noduno agent worker on selected devices (supervisor brings it back in ~1s).",
		RequiredPermission: permissions.PermDevicesManage, RequiredCapability: capabilities.CapSysMgmt,
		SupportedOS: allOS, RequireOnline: true, RequireManage: true, Risk: RiskMedium, TimeoutSeconds: 15,
		BulkEligible: true, ScheduleEligible: true, AuditCategory: events.CatAgent,
	},
	{
		ID: "agent.revoke", Name: "Revoke Device Credentials", Category: "Agent", Version: 1,
		Description:        "Decommission selected devices and revoke their authentication tokens while preserving audit logs.",
		RequiredPermission: permissions.PermDevicesRevoke,
		SupportedOS: allOS, RequireManage: true,
		Risk: RiskCritical, Destructive: true, ConfirmRequired: true, TimeoutSeconds: 15,
		BulkEligible: true, ScheduleEligible: false, AuditCategory: events.CatAgent,
	},

	// Export (Bulk clipboard + Scheduled exports)
	{
		ID: "export.json", Name: "Export Selected Devices (JSON)", Category: "Export", Version: 1,
		Description:        "Copy structured JSON inventory for selected devices to clipboard.",
		RequiredPermission: permissions.PermDevicesView,
		SupportedOS: allOS, Risk: RiskLow, TimeoutSeconds: 5,
		BulkEligible: true, ScheduleEligible: false, AuditCategory: events.CatExport,
	},
	{
		ID: "export.devices", Name: "Scheduled Device Inventory Export", Category: "Export", Version: 1,
		Description:        "Generate a scheduled export of device inventory and status.",
		RequiredPermission: permissions.PermDevicesView,
		SupportedOS: allOS, Risk: RiskLow, TimeoutSeconds: 30,
		BulkEligible: false, ScheduleEligible: true, AuditCategory: events.CatExport,
	},
	{
		ID: "export.audit", Name: "Scheduled Audit Log Export", Category: "Export", Version: 1,
		Description:        "Generate a scheduled export of tamper-evident audit logs.",
		RequiredPermission: permissions.PermAuditView,
		SupportedOS: allOS, Risk: RiskLow, TimeoutSeconds: 30,
		BulkEligible: false, ScheduleEligible: true, AuditCategory: events.CatExport,
	},
}

// Catalog returns a copy of all canonical action definitions.
func Catalog() []ActionDef {
	out := make([]ActionDef, len(catalog))
	copy(out, catalog)
	return out
}

// ByID looks up a canonical action definition by ID.
func ByID(id string) (ActionDef, bool) {
	for _, a := range catalog {
		if a.ID == id {
			return a, true
		}
	}
	return ActionDef{}, false
}

// BulkEligible returns all canonical actions eligible for multi-target bulk execution.
func BulkEligible() []ActionDef {
	var out []ActionDef
	for _, a := range catalog {
		if a.BulkEligible {
			out = append(out, a)
		}
	}
	return out
}

// Scheduleable returns all canonical actions eligible for automated scheduled execution.
// Interactive and privacy-sensitive operations (screen, camera, mic, clipboard, location) are excluded.
func Scheduleable() []ActionDef {
	var out []ActionDef
	for _, a := range catalog {
		if a.ScheduleEligible {
			out = append(out, a)
		}
	}
	return out
}

// ValidateParams validates a parameter map against the canonical ParamDef schema for actionID.
func ValidateParams(actionID string, params map[string]string) error {
	def, ok := ByID(actionID)
	if !ok {
		return apperrors.NotFound("unknown action: %s", actionID)
	}
	for _, p := range def.Params {
		val := strings.TrimSpace(params[p.Key])
		if val == "" {
			if p.Required {
				return apperrors.Validation("missing required parameter %q for action %s", p.Label, def.ID)
			}
			continue
		}
		switch p.Kind {
		case ParamInt:
			n, err := strconv.Atoi(val)
			if err != nil {
				return apperrors.Validation("parameter %q must be an integer", p.Label)
			}
			if p.Min != nil && n < *p.Min {
				return apperrors.Validation("parameter %q must be at least %d", p.Label, *p.Min)
			}
			if p.Max != nil && n > *p.Max {
				return apperrors.Validation("parameter %q must be at most %d", p.Label, *p.Max)
			}
		case ParamSelect:
			if len(p.Options) > 0 && !slices.Contains(p.Options, val) {
				return apperrors.Validation("parameter %q has unsupported value %q", p.Label, val)
			}
		case ParamBool:
			if val != "true" && val != "false" {
				return apperrors.Validation("parameter %q must be true or false", p.Label)
			}
		}
	}
	return nil
}
