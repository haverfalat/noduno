//go:build windows

package hardware

import (
	"net"
	"slices"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"noduno/internal/agent/ipc"
	"noduno/internal/agent/terminal"
	"noduno/pkg/core/capabilities"
	"noduno/pkg/protocol"
)

func InteractiveWindowsSession() bool {
	var session uint32
	return windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &session) == nil && session != 0
}

func PopulateReport(r *protocol.Report) {
	interactive := ipc.IsSession0() || InteractiveWindowsSession() || ipc.GlobalSessionMgr.ConnectedSessionID() != 0
	terminalErr := terminal.Support()
	r.Capabilities = slices.DeleteFunc(r.Capabilities, func(id string) bool {
		switch id {
		case capabilities.CapScreen, capabilities.CapMultiMonitor, capabilities.CapClipboard:
			return !interactive
		case capabilities.CapTerminal:
			return terminalErr != nil
		}
		return false
	})

	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\BIOS`, registry.READ); err == nil {
		mfg, _, _ := k.GetStringValue("SystemManufacturer")
		prod, _, _ := k.GetStringValue("SystemProductName")
		_ = k.Close()
		r.Model = strings.TrimSpace(strings.TrimSpace(mfg) + " " + strings.TrimSpace(prod))
	}

	const displayClassPath = `SYSTEM\CurrentControlSet\Control\Class\{4d36e968-e325-11ce-bfc1-08002be10318}`
	if cls, err := registry.OpenKey(registry.LOCAL_MACHINE, displayClassPath, registry.READ); err == nil {
		subkeys, _ := cls.ReadSubKeyNames(-1)
		_ = cls.Close()
		seen := map[string]bool{}
		for _, sub := range subkeys {
			if len(sub) != 4 {
				continue
			}
			sk, err := registry.OpenKey(registry.LOCAL_MACHINE, displayClassPath+`\`+sub, registry.READ)
			if err != nil {
				continue
			}
			name, _, _ := sk.GetStringValue("DriverDesc")
			_ = sk.Close()
			name = strings.TrimSpace(name)
			if name != "" && !seen[name] {
				seen[name] = true
				r.Graphics = append(r.Graphics, name)
			}
		}
	}
}

func PortNames() map[string]string {
	names := map[string]string{}
	const netClassPath = `SYSTEM\CurrentControlSet\Control\Class\{4d36e972-e325-11ce-bfc1-08002be10318}`
	const netConnPath = `SYSTEM\CurrentControlSet\Control\Network\{4D36E972-E325-11CE-BFC1-08002BE10318}`

	descByGUID := map[string]string{}
	if cls, err := registry.OpenKey(registry.LOCAL_MACHINE, netClassPath, registry.READ); err == nil {
		subkeys, _ := cls.ReadSubKeyNames(-1)
		_ = cls.Close()
		for _, sub := range subkeys {
			if len(sub) != 4 {
				continue
			}
			sk, err := registry.OpenKey(registry.LOCAL_MACHINE, netClassPath+`\`+sub, registry.READ)
			if err != nil {
				continue
			}
			guid, _, _ := sk.GetStringValue("NetCfgInstanceId")
			desc, _, _ := sk.GetStringValue("DriverDesc")
			_ = sk.Close()
			if guid != "" && desc != "" {
				descByGUID[strings.ToUpper(guid)] = strings.TrimSpace(desc)
			}
		}
	}

	if root, err := registry.OpenKey(registry.LOCAL_MACHINE, netConnPath, registry.READ); err == nil {
		guids, _ := root.ReadSubKeyNames(-1)
		_ = root.Close()
		for _, g := range guids {
			ck, err := registry.OpenKey(registry.LOCAL_MACHINE, netConnPath+`\`+g+`\Connection`, registry.READ)
			if err != nil {
				continue
			}
			friendly, _, _ := ck.GetStringValue("Name")
			_ = ck.Close()
			if friendly != "" {
				if desc, ok := descByGUID[strings.ToUpper(g)]; ok {
					names[friendly] = desc
				}
			}
		}
	}

	if len(names) == 0 {
		if ifaces, err := net.Interfaces(); err == nil {
			for _, iface := range ifaces {
				names[iface.Name] = iface.Name
			}
		}
	}
	return names
}
