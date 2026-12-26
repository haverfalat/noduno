package permissions

import "noduno/pkg/protocol"

const (
	ScopeGlobal      = "global"
	ScopeDeviceGroup = "device_group"
	ScopeDevice      = "device"
)

const (
	EffectAllow = "allow"
	EffectDeny  = "deny"
)

const (
	PermAccountsView              = "accounts.view"
	PermAccountsCreate            = "accounts.create"
	PermAccountsEdit              = "accounts.edit"
	PermAccountsManagePermissions = "accounts.manage_permissions"
	PermGroupsView                = "groups.view"
	PermGroupsManage              = "groups.manage"
	PermRolesView                 = "roles.view"
	PermRolesManage               = "roles.manage"
	PermPoliciesManage            = "policies.manage"

	PermDevicesView   = "devices.view"
	PermDevicesEnroll = "devices.enroll"
	PermDevicesManage = "devices.manage"
	PermDevicesRevoke = "devices.revoke"
	PermDevicesPower  = "devices.power"
	PermReleasesPub   = "releases.publish"

	PermRemoteScreen         = "remote.screen"
	PermRemoteDesktopView    = "remote_desktop.view"
	PermRemoteDesktopControl = "remote_desktop.control"
	PermRemoteDesktopDisplay = "remote_desktop.manage_displays"
	PermRemoteDesktopCapture = "remote_desktop.capture"
	PermRemoteRDP            = "remote.rdp"
	PermRemoteVNC            = "remote.vnc"
	PermRemoteCamera         = "remote.camera"
	PermRemoteAudio          = "remote.audio"
	PermRemoteAudioListen    = "remote.audio.listen"
	PermRemoteAudioTalk      = "remote.audio.talk"
	PermRestrictionsManage   = "restrictions.manage"
	PermProfilesManage       = "profiles.manage"
	PermActivityView         = "activity.view"
	PermClipboardView        = "clipboard.view"
	PermClipboardRead        = "clipboard.read"
	PermClipboardWrite       = "clipboard.write"
	PermClipboardSync        = "clipboard.sync"
	PermLocationView         = "location.view"
	PermLocationRead         = "location.read"
	PermTerminalExecute      = "terminal.execute"
	PermNetworkForward       = "network.forward"
	PermNetworkRoutes        = "network.routes.manage"
	PermNotificationsSend    = "notifications.send"

	PermFilesView     = "files.view"
	PermFilesDownload = "files.download"
	PermFilesUpload   = "files.upload"
	PermFilesDelete   = "files.delete"

	PermProcessesView      = "processes.view"
	PermProcessesTerminate = "processes.terminate"
	PermServicesView       = "services.view"
	PermServicesManage     = "services.manage"
	PermRegistryView       = "registry.view"
	PermRegistryEdit       = "registry.edit"
	PermHardwareManage     = "hardware.manage"

	PermMonitoringView = "monitoring.view"
	PermAuditView      = "audit.view"
	PermOperationsBulk = "operations.bulk"
)

var catalog = []protocol.PermissionDef{

	{ID: PermAccountsView, Category: "Accounts & IAM", Name: "View accounts", Description: "View user accounts, status, and metadata"},
	{ID: PermAccountsCreate, Category: "Accounts & IAM", Name: "Create accounts", Description: "Create new user accounts", Sensitive: true},
	{ID: PermAccountsEdit, Category: "Accounts & IAM", Name: "Edit accounts", Description: "Edit account metadata, status, and suspension", Sensitive: true},
	{ID: PermAccountsManagePermissions, Category: "Accounts & IAM", Name: "Manage permissions", Description: "Assign roles, groups, direct permissions, and policies", Sensitive: true},
	{ID: PermGroupsView, Category: "Accounts & IAM", Name: "View groups", Description: "View account groups and device groups"},
	{ID: PermGroupsManage, Category: "Accounts & IAM", Name: "Manage groups", Description: "Create, edit, delete groups and memberships", Sensitive: true},
	{ID: PermRolesView, Category: "Accounts & IAM", Name: "View roles", Description: "Inspect system and custom roles"},
	{ID: PermRolesManage, Category: "Accounts & IAM", Name: "Manage roles", Description: "Create, edit, and delete custom roles", Sensitive: true},
	{ID: PermPoliciesManage, Category: "Accounts & IAM", Name: "Manage policies", Description: "Create and bind allow/deny/conditional policies", Sensitive: true},

	{ID: PermDevicesView, Category: "Devices", Name: "View devices", Description: "View device inventory, hardware, and status"},
	{ID: PermDevicesEnroll, Category: "Devices", Name: "Enroll devices", Description: "Generate invite codes and installers"},
	{ID: PermDevicesManage, Category: "Devices", Name: "Manage devices", Description: "Modify device settings and remove devices", Sensitive: true},
	{ID: PermProfilesManage, Category: "Devices", Name: "Manage agent profiles", Description: "Create, revise, and roll out agent configuration profiles", Sensitive: true},
	{ID: PermDevicesRevoke, Category: "Devices", Name: "Revoke credentials", Description: "Decommission and revoke device authentication", Sensitive: true},
	{ID: PermDevicesPower, Category: "Devices", Name: "Power control", Description: "Sleep, hibernate, restart, or shut down devices", Sensitive: true},
	{ID: PermReleasesPub, Category: "Devices", Name: "Publish agent updates", Description: "Upload and publish OTA agent releases", Sensitive: true},

	{ID: PermRemoteScreen, Category: "Remote Control", Name: "Remote desktop", Description: "View and control remote displays", Sensitive: true},
	{ID: PermRemoteDesktopView, Category: "Remote Control", Name: "Remote desktop view", Description: "View remote displays (read-only)", Sensitive: true},
	{ID: PermRemoteDesktopControl, Category: "Remote Control", Name: "Remote desktop control", Description: "Send mouse, keyboard, and scroll input", Sensitive: true},
	{ID: PermRemoteDesktopDisplay, Category: "Remote Control", Name: "Manage remote displays", Description: "Switch displays and multi-monitor layouts"},
	{ID: PermRemoteDesktopCapture, Category: "Remote Control", Name: "Capture screenshots", Description: "Save remote desktop screenshots"},
	{ID: PermRemoteRDP, Category: "Remote Control", Name: "RDP login tunnel", Description: "Open audited RDP login tunnels to endpoints or LAN hosts", Sensitive: true},
	{ID: PermRemoteVNC, Category: "Remote Control", Name: "VNC viewer", Description: "Connect to remote VNC servers over audited tunnels", Sensitive: true},
	{ID: PermRemoteCamera, Category: "Remote Control", Name: "Webcam preview", Description: "Discover and preview device webcams", Sensitive: true},
	{ID: PermRemoteAudio, Category: "Remote Control", Name: "Audio management", Description: "Control outputs, microphones, and live audio streaming", Sensitive: true},
	{ID: PermRemoteAudioListen, Category: "Remote Control", Name: "Listen to audio", Description: "Stream microphone input or system audio loopback", Sensitive: true},
	{ID: PermRemoteAudioTalk, Category: "Remote Control", Name: "Talkback & broadcast audio", Description: "Speak to devices or broadcast audio/media playback", Sensitive: true},
	{ID: PermRestrictionsManage, Category: "Remote Control", Name: "Restrictions & screen cast", Description: "Apply device lockdown restrictions and live screen casting", Sensitive: true},
	{ID: PermClipboardView, Category: "Remote Control", Name: "Clipboard status", Description: "Inspect clipboard availability and format"},
	{ID: PermClipboardRead, Category: "Remote Control", Name: "Read clipboard", Description: "Retrieve remote clipboard text", Sensitive: true},
	{ID: PermClipboardWrite, Category: "Remote Control", Name: "Write clipboard", Description: "Modify or clear remote clipboard", Sensitive: true},
	{ID: PermClipboardSync, Category: "Remote Control", Name: "Clipboard sync", Description: "Enable live clipboard synchronization", Sensitive: true},
	{ID: PermLocationView, Category: "Remote Control", Name: "Location status", Description: "View device location availability"},
	{ID: PermLocationRead, Category: "Remote Control", Name: "Read location", Description: "Retrieve authorized device location", Sensitive: true},
	{ID: PermTerminalExecute, Category: "Remote Control", Name: "Terminal & scripts", Description: "Open interactive shells and run bulk commands", Sensitive: true},
	{ID: PermNetworkForward, Category: "Remote Control", Name: "TCP port forwarding", Description: "Open a tunnel to a service listening on a device's loopback interface", Sensitive: true},
	{ID: PermNetworkRoutes, Category: "Remote Control", Name: "Manage VPN routes", Description: "Change exit node and subnet route advertisements", Sensitive: true},
	{ID: PermNotificationsSend, Category: "Remote Control", Name: "Send alert popups", Description: "Display interactive alert dialogs on devices"},

	{ID: PermFilesView, Category: "Files", Name: "Browse files", Description: "List directories and inspect file metadata"},
	{ID: PermFilesDownload, Category: "Files", Name: "Download files", Description: "Download files and ZIP archives from devices"},
	{ID: PermFilesUpload, Category: "Files", Name: "Upload & edit files", Description: "Upload, create, edit, rename, copy, and move files", Sensitive: true},
	{ID: PermFilesDelete, Category: "Files", Name: "Delete files", Description: "Permanently delete remote files and folders", Sensitive: true},

	{ID: PermProcessesView, Category: "System Management", Name: "View processes", Description: "Inspect running processes and resource usage"},
	{ID: PermProcessesTerminate, Category: "System Management", Name: "Terminate processes", Description: "Gracefully terminate or force-kill processes", Sensitive: true},
	{ID: PermServicesView, Category: "System Management", Name: "View services", Description: "List OS services and startup configuration"},
	{ID: PermServicesManage, Category: "System Management", Name: "Control services", Description: "Start, stop, restart, and configure service startup", Sensitive: true},
	{ID: PermRegistryView, Category: "System Management", Name: "View Registry / Config", Description: "Browse Windows Registry keys or Unix sysctl config"},
	{ID: PermRegistryEdit, Category: "System Management", Name: "Edit Registry / Config", Description: "Modify Registry values or system configuration", Sensitive: true},
	{ID: PermHardwareManage, Category: "System Management", Name: "Hardware & peripherals", Description: "Inspect peripherals and control optical drives"},

	{ID: PermMonitoringView, Category: "Monitoring & Audit", Name: "Monitoring & diagnostics", Description: "View live metrics, history, network diagnostics, and logs"},
	{ID: PermActivityView, Category: "Monitoring & Audit", Name: "Activity history", Description: "View application usage, disk activity, and periodic screenshots", Sensitive: true},
	{ID: PermAuditView, Category: "Monitoring & Audit", Name: "View audit logs", Description: "Inspect and export tamper-evident audit history"},
	{ID: PermOperationsBulk, Category: "Monitoring & Audit", Name: "Execute bulk actions", Description: "Run multi-device bulk jobs across authorized targets", Sensitive: true},
}

func Catalog() []protocol.PermissionDef {
	out := make([]protocol.PermissionDef, len(catalog))
	copy(out, catalog)
	return out
}

func AllIDs() []string {
	out := make([]string, len(catalog))
	for i, p := range catalog {
		out[i] = p.ID
	}
	return out
}

func Valid(id string) bool {
	if id == "*" {
		return true
	}
	for _, p := range catalog {
		if p.ID == id {
			return true
		}
	}
	return false
}

func SessionPermission(kind string) string {
	switch kind {
	case "screen":
		return PermRemoteScreen
	case "camera":
		return PermRemoteCamera
	case "audio":
		return PermRemoteAudio
	case protocol.VPNRoutesSession:
		return PermNetworkRoutes
	case protocol.PortForwardSession:
		return PermNetworkForward
	case "terminal":
		return PermTerminalExecute
	case "files":
		return PermFilesView
	default:
		return ""
	}
}

func DefaultSystemRoles() []protocol.Role {
	return []protocol.Role{
		{Name: "Super Administrator", Description: "Full unrestricted system and authorization control", System: true, Permissions: AllIDs()},
		{Name: "Administrator", Description: "Broad platform administration excluding super-admin protections", System: true, Permissions: []string{
			PermAccountsView, PermAccountsCreate, PermAccountsEdit, PermGroupsView, PermGroupsManage, PermRolesView,
			PermDevicesView, PermDevicesEnroll, PermDevicesManage, PermProfilesManage, PermDevicesRevoke, PermDevicesPower, PermReleasesPub,
			PermRemoteScreen, PermRemoteRDP, PermRemoteVNC, PermRemoteCamera, PermRemoteAudio, PermRemoteAudioListen, PermRemoteAudioTalk, PermRestrictionsManage,
			PermTerminalExecute, PermNotificationsSend, PermNetworkForward, PermNetworkRoutes,
			PermFilesView, PermFilesDownload, PermFilesUpload, PermFilesDelete,
			PermProcessesView, PermProcessesTerminate, PermServicesView, PermServicesManage, PermRegistryView, PermRegistryEdit, PermHardwareManage,
			PermMonitoringView, PermActivityView, PermAuditView, PermOperationsBulk,
		}},
		{Name: "Account Administrator", Description: "Manage accounts, account groups, roles, and access assignments", System: true, Permissions: []string{
			PermAccountsView, PermAccountsCreate, PermAccountsEdit, PermAccountsManagePermissions, PermGroupsView, PermGroupsManage, PermRolesView, PermRolesManage, PermPoliciesManage, PermAuditView,
		}},
		{Name: "Device Administrator", Description: "Full operational control over authorized devices and agents", System: true, Permissions: []string{
			PermDevicesView, PermDevicesEnroll, PermDevicesManage, PermProfilesManage, PermDevicesPower,
			PermRemoteScreen, PermRemoteRDP, PermRemoteVNC, PermRemoteCamera, PermRemoteAudio, PermRemoteAudioListen, PermRemoteAudioTalk, PermRestrictionsManage,
			PermTerminalExecute, PermNotificationsSend, PermNetworkForward, PermNetworkRoutes,
			PermFilesView, PermFilesDownload, PermFilesUpload, PermFilesDelete,
			PermProcessesView, PermProcessesTerminate, PermServicesView, PermServicesManage, PermRegistryView, PermRegistryEdit, PermHardwareManage,
			PermMonitoringView, PermActivityView, PermOperationsBulk,
		}},
		{Name: "Operator", Description: "Execute day-to-day operational support tasks on authorized devices", System: true, Permissions: []string{
			PermDevicesView, PermRemoteScreen, PermRemoteRDP, PermRemoteVNC, PermRemoteAudio, PermRemoteAudioListen, PermRemoteAudioTalk, PermRestrictionsManage,
			PermTerminalExecute, PermNotificationsSend,
			PermFilesView, PermFilesDownload, PermFilesUpload, PermProcessesView, PermProcessesTerminate, PermServicesView, PermServicesManage, PermMonitoringView, PermActivityView, PermOperationsBulk,
		}},
		{Name: "Monitoring Operator", Description: "View live metrics, diagnostics, processes, services, and logs", System: true, Permissions: []string{
			PermDevicesView, PermProcessesView, PermServicesView, PermRegistryView, PermHardwareManage, PermMonitoringView, PermActivityView,
		}},
		{Name: "Read Only", Description: "Inspect devices and status without making modifications", System: true, Permissions: []string{
			PermDevicesView, PermGroupsView, PermProcessesView, PermServicesView, PermFilesView, PermMonitoringView,
		}},
		{Name: "Auditor", Description: "Inspect tamper-evident audit logs, accounts, roles, and policies", System: true, Permissions: []string{
			PermAccountsView, PermGroupsView, PermRolesView, PermDevicesView, PermAuditView,
		}},
	}
}
