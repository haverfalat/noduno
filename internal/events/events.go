package events

import "strings"

// Canonical event categories shared across Audit logging, API filters, Actions, and Admin UI.
const (
	CatAuth          = "auth"
	CatIAM           = "iam"
	CatRemoteDesktop = "remote_desktop"
	CatClipboard     = "clipboard"
	CatLocation      = "location"
	CatNotifications = "notifications"
	CatSysMgmt       = "sysmgmt"
	CatFiles         = "files"
	CatRelease       = "release"
	CatAgent         = "agent"
	CatScheduler      = "scheduler"
	CatExport         = "export"
	CatDeviceActivity = "device_activity"
	CatAudit          = "audit"
)

// Canonical event severity levels.
const (
	SevTrace    = "TRACE"
	SevDebug    = "DEBUG"
	SevInfo     = "INFO"
	SevWarn     = "WARN"
	SevError    = "ERROR"
	SevCritical = "CRITICAL"
)

// Categories returns all canonical event categories for filtering and validation.
func Categories() []string {
	return []string{
		CatAuth, CatIAM, CatRemoteDesktop, CatClipboard, CatLocation,
		CatNotifications, CatSysMgmt, CatFiles, CatRelease, CatAgent,
		CatScheduler, CatExport, CatDeviceActivity, CatAudit,
	}
}

// Severities returns the standard severity filter list.
func Severities() []string {
	return []string{SevInfo, SevWarn, SevError, SevCritical}
}

// InferCategory maps an action string to its canonical event category.
func InferCategory(action string) string {
	switch {
	case strings.HasPrefix(action, "auth."):
		return CatAuth
	case strings.HasPrefix(action, "iam."):
		return CatIAM
	case strings.HasPrefix(action, "popup.") || strings.HasPrefix(action, "notify."):
		return CatNotifications
	case strings.HasPrefix(action, "clipboard.") || strings.HasPrefix(action, "clip."):
		return CatClipboard
	case strings.HasPrefix(action, "location.") || strings.HasPrefix(action, "loc."):
		return CatLocation
	case strings.HasPrefix(action, "remote_desktop.") || strings.Contains(action, ".screen"):
		return CatRemoteDesktop
	case strings.HasPrefix(action, "file.") || strings.HasPrefix(action, "files.") || strings.Contains(action, ".files"):
		return CatFiles
	case strings.HasPrefix(action, "release."):
		return CatRelease
	case strings.HasPrefix(action, "device.usb.") || strings.HasPrefix(action, "device.volume.") || strings.HasPrefix(action, "device.optical.") || strings.HasPrefix(action, "device.session.") || strings.HasPrefix(action, "device.app."):
		return CatDeviceActivity
	case strings.HasPrefix(action, "device.") || strings.HasPrefix(action, "agent."):
		return CatAgent
	case strings.HasPrefix(action, "schedule."):
		return CatScheduler
	case strings.HasPrefix(action, "export."):
		return CatExport
	case strings.HasPrefix(action, "sysmgmt.") || strings.HasPrefix(action, "svc.") || strings.HasPrefix(action, "proc.") || strings.HasPrefix(action, "diag.") || strings.HasPrefix(action, "sys."):
		return CatSysMgmt
	default:
		return CatAudit
	}
}

// RedactMap strips sensitive credential/secret keys from event metadata before persistence.
func RedactMap(in map[string]any) map[string]any {
	if len(in) == 0 {
		return in
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		lk := strings.ToLower(k)
		if strings.Contains(lk, "password") || strings.Contains(lk, "secret") || strings.Contains(lk, "token") || strings.Contains(lk, "private_key") {
			out[k] = "[REDACTED]"
			continue
		}
		out[k] = v
	}
	return out
}
