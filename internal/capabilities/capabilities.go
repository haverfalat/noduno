package capabilities

import (
	"fmt"
	"noduno/internal/protocol"
	"slices"
	"strings"
)

// Canonical capability identifiers advertised by agents and validated by API & Admin.
const (
	CapFiles        = "files"
	CapTerminal     = "terminal"
	CapScreen       = "screen"
	CapMultiMonitor = "multi_monitor"
	CapCamera       = "camera"
	CapAudio        = "audio"
	CapSysMgmt      = "sysmgmt"
	CapClipboard    = "clipboard"
	CapLocation     = "location"
)

// Def describes a canonical device/agent capability.
type Def struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Description     string   `json:"description"`
	SupportedOS     []string `json:"supported_os"`
	SessionKind     string   `json:"session_kind,omitempty"`
	RequiresConsent bool     `json:"requires_consent,omitempty"`
}

var catalog = []Def{
	{ID: CapFiles, Name: "File Management", Description: "Remote filesystem browsing, upload, download, ZIP, and editing", SupportedOS: []string{"darwin", "linux", "windows", "android"}, SessionKind: "files"},
	{ID: CapTerminal, Name: "Interactive Terminal", Description: "PTY shell execution, script running, and user/elevation switching", SupportedOS: []string{"darwin", "linux", "windows", "android"}, SessionKind: "terminal"},
	{ID: CapScreen, Name: "Remote Desktop", Description: "Real-time screen streaming and authorized input control", SupportedOS: []string{"darwin", "linux", "windows", "android"}, SessionKind: "screen", RequiresConsent: true},
	{ID: CapMultiMonitor, Name: "Multi-Monitor Layouts", Description: "Display enumeration and simultaneous multi-display compositing", SupportedOS: []string{"darwin", "linux", "windows"}, SessionKind: "screen", RequiresConsent: true},
	{ID: CapCamera, Name: "Webcam Preview", Description: "Camera discovery and live video preview", SupportedOS: []string{"darwin", "linux", "windows", "android"}, SessionKind: "camera", RequiresConsent: true},
	{ID: CapAudio, Name: "Audio Management", Description: "Output/input device control, microphone level monitoring, and PCM streaming", SupportedOS: []string{"darwin", "linux", "windows", "android"}, SessionKind: "audio", RequiresConsent: true},
	{ID: CapSysMgmt, Name: "System Management", Description: "Processes, services, registry/sysctl, hardware, diagnostics, popups, and power control", SupportedOS: []string{"darwin", "linux", "windows", "android"}, SessionKind: "sysmgmt"},
	{ID: CapClipboard, Name: "Clipboard Control", Description: "Explicit on-demand clipboard read, write, clear, and opt-in sync", SupportedOS: []string{"darwin", "linux", "windows", "android"}, SessionKind: "sysmgmt", RequiresConsent: true},
	{ID: CapLocation, Name: "Native Location", Description: "On-demand native OS location retrieval (CoreLocation, GeoCoordinateWatcher, gpsd)", SupportedOS: []string{"darwin", "linux", "windows", "android"}, SessionKind: "sysmgmt", RequiresConsent: true},
	{ID: protocol.PortForwardSession, Name: "TCP Port Forwarding", Description: "Connect a local TCP port to a service on an authorized device", SupportedOS: []string{"darwin", "linux", "windows"}, SessionKind: protocol.PortForwardSession},
	{ID: protocol.VPNRoutesSession, Name: "VPN Subnet Routes", Description: "Configure per-device CIDR subnet routes and multi-device access routing", SupportedOS: []string{"darwin", "linux", "windows"}, SessionKind: protocol.VPNRoutesSession},
}

// Catalog returns a copy of all canonical capability definitions.
func Catalog() []Def {
	out := make([]Def, len(catalog))
	copy(out, catalog)
	return out
}

// AllIDs returns all canonical capability identifiers in deterministic order.
func AllIDs() []string {
	out := make([]string, len(catalog))
	for i, c := range catalog {
		out[i] = c.ID
	}
	return out
}

// ByID looks up a capability definition by its canonical ID.
func ByID(id string) (Def, bool) {
	for _, c := range catalog {
		if c.ID == id {
			return c, true
		}
	}
	return Def{}, false
}

// Valid reports whether id is a registered canonical capability.
func Valid(id string) bool {
	_, ok := ByID(id)
	return ok
}

// ValidSessionKind reports whether kind is a supported WebSocket session type.
func ValidSessionKind(kind string) bool {
	switch kind {
	case "terminal", "files", "screen", "camera", "audio", "sysmgmt", protocol.PortForwardSession, protocol.VPNRoutesSession:
		return true
	default:
		return false
	}
}

// CheckCompatibility verifies whether a device OS and advertised capability set support capID.
// Returns (true, "") when supported, or (false, reason) explaining whether the OS or agent lacks support.
func CheckCompatibility(capID, deviceOS string, advertised []string) (bool, string) {
	if capID == "" {
		return true, ""
	}
	def, ok := ByID(capID)
	if !ok {
		return false, fmt.Sprintf("Unknown capability: %s", capID)
	}
	osNorm := strings.ToLower(strings.TrimSpace(deviceOS))
	if osNorm != "" && len(def.SupportedOS) > 0 && !slices.Contains(def.SupportedOS, osNorm) {
		return false, fmt.Sprintf("Unsupported on %s", deviceOS)
	}
	if !slices.Contains(advertised, capID) {
		return false, fmt.Sprintf("Agent lacks capability: %s", capID)
	}
	return true, ""
}
