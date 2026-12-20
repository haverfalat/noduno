package deployment

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"

	"noduno/internal/client"
)

type UninstallReport struct {
	Removed               []string `json:"removed"`
	Remaining             []string `json:"remaining,omitempty"`
	Failed                []string `json:"failed,omitempty"`
	CredentialRevoked     bool     `json:"credential_revoked"`
	BackendDecommissioned bool     `json:"backend_decommissioned"`
	ServiceStatus         string   `json:"service_status"`
}

// Only known regular files are owned by the Windows installation. Never
// recurse into an unexpected directory or follow a reparse point.
var windowsAgentFilename = regexp.MustCompile(`^(config\.json|state\.json|install\.lock|supervisor\.(exe|lock|lease)|agent(-[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}-[0-9]{2}-[0-9]{2}\.[0-9]{3})?\.log|\.state-[0-9]+|\.download-[0-9]+\.exe|(health-)?(initial|[a-fA-F0-9]{64})\.exe|health-(initial|[a-fA-F0-9]{64})\.exe\.running)$`)

func (rep *UninstallReport) removeWindowsFile(root string, e os.DirEntry) {
	full := filepath.Join(root, e.Name())
	if !e.Type().IsRegular() || !windowsAgentFilename.MatchString(e.Name()) {
		rep.Remaining = append(rep.Remaining, full)
		return
	}
	if err := os.Remove(full); err != nil {
		rep.Failed = append(rep.Failed, full+": "+err.Error())
		rep.Remaining = append(rep.Remaining, full)
		return
	}
	rep.Removed = append(rep.Removed, full)
}

func Uninstall(userMode bool) UninstallReport {
	rep := UninstallReport{ServiceStatus: "not_installed"}
	root := Root()
	if userMode {
		root = UserRoot()
	}

	// 1. Attempt backend credential revocation & decommissioning before removing config.
	var cfg Config
	cfgPath := filepath.Join(root, "config.json")
	if err := Read(cfgPath, &cfg); err != nil {
		if !os.IsNotExist(err) {
			rep.Failed = append(rep.Failed, "cannot read device configuration to revoke credentials")
		}
	} else if cfg.Server != "" && cfg.Token != "" {
		c := client.Client{Server: cfg.Server, Token: cfg.Token}
		if err := c.Do("POST", "/agent/decommission", nil, nil); err == nil {
			rep.BackendDecommissioned = true
			rep.CredentialRevoked = true
		} else {
			rep.Failed = append(rep.Failed, fmt.Sprintf("backend decommission (device may be offline; revoke in Admin Console): %v", err))
		}
	}

	// 2. Stop and unregister native OS service.
	s, err := nativeWithMode(root, userMode)
	if err != nil {
		rep.ServiceStatus = "unknown"
		rep.Failed = append(rep.Failed, "service lookup: "+err.Error())
	} else {
		if stopErr := s.Stop(); stopErr != nil {
			rep.Failed = append(rep.Failed, "service stop: "+stopErr.Error())
		} else {
			rep.Removed = append(rep.Removed, "service:stopped")
		}
		if uninstErr := s.Uninstall(); uninstErr != nil {
			rep.Failed = append(rep.Failed, "service uninstall: "+uninstErr.Error())
			rep.ServiceStatus = "uninstall_error"
		} else {
			rep.Removed = append(rep.Removed, "service:unregistered")
			rep.ServiceStatus = "removed"
		}
	}

	// 3. Remove agent-owned files inside root only (never touch unrelated user files).
	entries, err := os.ReadDir(root)
	if err == nil {
		for _, e := range entries {
			if runtime.GOOS == "windows" {
				rep.removeWindowsFile(root, e)
				continue
			}
			full := filepath.Join(root, e.Name())
			if err := os.RemoveAll(full); err != nil {
				rep.Failed = append(rep.Failed, full+": "+err.Error())
				rep.Remaining = append(rep.Remaining, full)
			} else {
				rep.Removed = append(rep.Removed, full)
			}
		}
		if err := os.Remove(root); err == nil {
			rep.Removed = append(rep.Removed, root)
		} else if _, statErr := os.Stat(root); statErr == nil {
			rep.Remaining = append(rep.Remaining, root)
		}
	} else if !os.IsNotExist(err) {
		rep.Failed = append(rep.Failed, root+": "+err.Error())
	}

	// 4. Platform-specific launchd plist cleanup if left behind on macOS.
	if runtime.GOOS == "darwin" {
		plist := "/Library/LaunchDaemons/io.noduno.agent.plist"
		if userMode {
			if home, err := os.UserHomeDir(); err == nil {
				plist = filepath.Join(home, "Library", "LaunchAgents", "io.noduno.agent.plist")
			}
		}
		if _, err := os.Stat(plist); err == nil {
			if err := os.Remove(plist); err == nil {
				rep.Removed = append(rep.Removed, plist)
			} else {
				rep.Remaining = append(rep.Remaining, plist)
			}
		}
	}
	return rep
}
