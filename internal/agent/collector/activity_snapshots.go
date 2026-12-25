package collector

import (
	"fmt"
	"log"
	"net"
	"strings"

	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/process"

	"noduno/internal/agent/ipc"
	"noduno/internal/agent/screen"
	"noduno/internal/agent/sysmgmt"
)

func snapshotNetworkAddrs() map[string]string {
	out := map[string]string{}
	safeProbe("net", func() {
		ifaces, err := net.Interfaces()
		if err != nil {
			return
		}
		for _, nif := range ifaces {
			if nif.Flags&net.FlagLoopback != 0 || nif.Flags&net.FlagUp == 0 {
				continue
			}
			addrs, err := nif.Addrs()
			if err != nil || len(addrs) == 0 {
				continue
			}
			var list []string
			for _, a := range addrs {
				list = append(list, a.String())
			}
			out[nif.Name] = strings.Join(list, ", ")
		}
	})
	return out
}

func snapshotDisplayNames() map[string]string {
	out := map[string]string{}
	safeProbe("displays", func() {
		for _, d := range screen.ListDisplays() {
			out[fmt.Sprintf("%d", d.ID)] = fmt.Sprintf("%s (%dx%d)", d.Name, d.Width, d.Height)
		}
	})
	return out
}

func snapshotUSB() map[string]string {
	out := map[string]string{}
	safeProbe("usb", func() {
		hw := sysmgmt.DiscoverHardware()
		for _, u := range hw.USB {
			if u.ID != "" {
				out[u.ID] = u.Name
			}
		}
	})
	return out
}

func snapshotOptical() map[string]string {
	out := map[string]string{}
	safeProbe("optical", func() {
		hw := sysmgmt.DiscoverHardware()
		for _, o := range hw.Optical {
			if o.ID != "" {
				out[o.ID] = o.MediaStatus
			}
		}
	})
	return out
}

func snapshotVolumes() map[string]string {
	out := map[string]string{}
	parts, err := disk.Partitions(false)
	if err != nil {
		return out
	}
	for _, p := range parts {
		if p.Fstype == "devfs" || p.Fstype == "autofs" {
			continue
		}
		out[p.Mountpoint] = fmt.Sprintf("%s (%s, %s)", p.Mountpoint, p.Device, p.Fstype)
	}
	return out
}

func snapshotUserSessions() map[string]string {
	out := map[string]string{}
	sessions, _ := ipc.CollectSessionReport()
	for _, s := range sessions {
		if s.Username == "" {
			continue
		}
		key := fmt.Sprintf("%d:%s", s.SessionID, s.Username)
		lbl := s.Username
		if s.Domain != "" {
			lbl = s.Domain + `\` + s.Username
		}
		out[key] = fmt.Sprintf("%s (Session %d · %s)", lbl, s.SessionID, s.State)
	}
	return out
}

type appSnap struct {
	pid  int32
	user string
}

var ignoredBackgroundProcs = map[string]bool{
	"svchost.exe": true, "conhost.exe": true, "powershell.exe": true, "cmd.exe": true,
	"backgroundtaskhost.exe": true, "runtimebroker.exe": true, "searchprotocolhost.exe": true,
	"wmiprvse.exe": true, "dllhost.exe": true, "taskhostw.exe": true, "audiodg.exe": true,
	"system": true, "idle": true, "csrss.exe": true, "wininit.exe": true, "services.exe": true,
	"lsass.exe": true, "smss.exe": true, "dwm.exe": true, "sihost.exe": true,
	"mdworker_shared": true, "mds_stores": true, "xpcproxy": true, "cfprefsd": true,
	"ps": true, "sh": true, "zsh": true, "bash": true, "system_profiler": true, "diskutil": true,
}

func snapshotUserApps() map[string]appSnap {
	out := map[string]appSnap{}
	procs, err := process.Processes()
	if err != nil {
		return out
	}
	for _, p := range procs {
		name, err := p.Name()
		if err != nil || name == "" {
			continue
		}
		ln := strings.ToLower(name)
		if ignoredBackgroundProcs[ln] || strings.HasPrefix(ln, "noduno") || strings.HasPrefix(ln, "com.apple.") {
			continue
		}
		u, _ := p.Username()
		lu := strings.ToLower(u)
		if lu == "" || lu == "root" || strings.Contains(lu, "nt authority\\system") || strings.Contains(lu, "local service") || strings.Contains(lu, "network service") {
			continue
		}
		if _, seen := out[name]; !seen {
			out[name] = appSnap{pid: p.Pid, user: u}
		}
	}
	return out
}

func safeProbe(name string, fn func()) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("collector probe %s panic: %v", name, r)
		}
	}()
	fn()
}
