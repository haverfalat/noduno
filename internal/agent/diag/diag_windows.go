//go:build windows

package diag

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"

	"noduno/pkg/protocol"
)

func checkWindowsSecurity() protocol.SecurityStatus {
	st := protocol.SecurityStatus{Firewall: "Unknown", AV: "Unknown", Updates: "Windows Update managed"}
	profiles := []struct{ label, path string }{
		{"Domain", `SYSTEM\CurrentControlSet\Services\SharedAccess\Parameters\FirewallPolicy\DomainProfile`},
		{"Private", `SYSTEM\CurrentControlSet\Services\SharedAccess\Parameters\FirewallPolicy\StandardProfile`},
		{"Public", `SYSTEM\CurrentControlSet\Services\SharedAccess\Parameters\FirewallPolicy\PublicProfile`},
	}
	var fwParts []string
	for _, p := range profiles {
		if k, err := registry.OpenKey(registry.LOCAL_MACHINE, p.path, registry.READ); err == nil {
			val, _, err := k.GetIntegerValue("EnableFirewall")
			_ = k.Close()
			if err == nil {
				state := "off"
				if val != 0 {
					state = "on"
				}
				fwParts = append(fwParts, fmt.Sprintf("%s=%s", p.label, state))
			}
		}
	}
	if len(fwParts) > 0 {
		st.Firewall = strings.Join(fwParts, ", ")
	}

	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows Defender\Real-Time Protection`, registry.READ); err == nil {
		disabled, _, err := k.GetIntegerValue("DisableRealtimeMonitoring")
		_ = k.Close()
		if err == nil && disabled == 1 {
			st.AV = "Windows Defender (Real-Time Disabled)"
		} else {
			st.AV = "Windows Defender (Real-Time Active)"
		}
	} else {
		st.AV = "Windows Defender"
	}
	return st
}

func listWindowsInstalledApps() []protocol.InstalledApp {
	paths := []struct {
		hive registry.Key
		sub  string
	}{
		{registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`},
		{registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall`},
		{registry.CURRENT_USER, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`},
	}
	seen := map[string]bool{}
	var apps []protocol.InstalledApp
	for _, p := range paths {
		root, err := registry.OpenKey(p.hive, p.sub, registry.READ)
		if err != nil {
			continue
		}
		subs, _ := root.ReadSubKeyNames(-1)
		_ = root.Close()
		for _, sub := range subs {
			k, err := registry.OpenKey(p.hive, p.sub+`\`+sub, registry.READ)
			if err != nil {
				continue
			}
			name, _, _ := k.GetStringValue("DisplayName")
			ver, _, _ := k.GetStringValue("DisplayVersion")
			pub, _, _ := k.GetStringValue("Publisher")
			loc, _, _ := k.GetStringValue("InstallLocation")
			_ = k.Close()
			name = strings.TrimSpace(name)
			if name == "" || seen[name] {
				continue
			}
			seen[name] = true
			apps = append(apps, protocol.InstalledApp{Name: name, Version: ver, Publisher: pub, Location: loc})
			if len(apps) >= 300 {
				return apps
			}
		}
	}
	return apps
}

func listWindowsStartupItems() []protocol.StartupItem {
	keys := []struct {
		hive  registry.Key
		sub   string
		scope string
	}{
		{registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\Run`, "HKLM Run"},
		{registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Run`, "HKLM Run (32-bit)"},
		{registry.CURRENT_USER, `SOFTWARE\Microsoft\Windows\CurrentVersion\Run`, "HKCU Run"},
	}
	var items []protocol.StartupItem
	for _, entry := range keys {
		k, err := registry.OpenKey(entry.hive, entry.sub, registry.READ)
		if err != nil {
			continue
		}
		names, _ := k.ReadValueNames(-1)
		for _, vn := range names {
			cmd, _, err := k.GetStringValue(vn)
			if err == nil && cmd != "" {
				items = append(items, protocol.StartupItem{Name: vn, Command: cmd, Scope: entry.scope, Enabled: true})
			}
		}
		_ = k.Close()
	}
	if appData := os.Getenv("APPDATA"); appData != "" {
		dir := filepath.Join(appData, `Microsoft\Windows\Start Menu\Programs\Startup`)
		if entries, err := os.ReadDir(dir); err == nil {
			for _, e := range entries {
				if !e.IsDir() {
					items = append(items, protocol.StartupItem{
						Name:    e.Name(),
						Command: filepath.Join(dir, e.Name()),
						Scope:   "User Startup Folder",
						Enabled: true,
					})
				}
			}
		}
	}
	return items
}
