package main

import (
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/process"

	"noduno/internal/client"
	"noduno/internal/events"
	"noduno/internal/protocol"
)

// startActivityMonitor autonomously watches the managed computer for notable local activity
// (USB devices plugged/unplugged, drives/volumes mounted/unmounted, optical media loaded/ejected,
// user logins/logouts, and interactive app launches/exits) and submits structured audit events
// to POST /agent/events so school administrators have a complete device activity timeline.
func startActivityMonitor(c client.Client) {
	go func() {
		// Allow initial enrollment & report to settle before taking baseline snapshot.
		time.Sleep(4 * time.Second)

		prevUSB := snapshotUSB()
		prevVols := snapshotVolumes()
		prevOptical := snapshotOptical()
		prevSessions := snapshotUserSessions()
		prevApps := snapshotUserApps()
		prevWinApp, prevWinTitle := getActiveWindowTitle()
		prevWindows := snapshotOpenWindows()
		prevNet := snapshotNetworkAddrs()
		prevDisplays := snapshotDisplayNames()
		lastTick := time.Now()

		tick := time.NewTicker(5 * time.Second)
		defer tick.Stop()

		for range tick.C {
			now := time.Now()
			var batch []protocol.AgentEvent

			// 0. Sleep / Wake detection.
			if gap := now.Sub(lastTick); gap > 25*time.Second {
				batch = append(batch, protocol.AgentEvent{
					Action:   "device.power.resume",
					Category: events.CatDeviceActivity,
					Severity: events.SevInfo,
					Detail:   fmt.Sprintf("System resumed after %s sleep/offline gap", gap.Round(time.Second)),
					Metadata: map[string]any{"gap_seconds": int64(gap.Seconds())},
				})
			}
			lastTick = now

			// 1. USB devices plugged in / unplugged.
			curUSB := snapshotUSB()
			for id, name := range curUSB {
				if _, existed := prevUSB[id]; !existed {
					batch = append(batch, protocol.AgentEvent{
						Action:   "device.usb.connected",
						Category: events.CatDeviceActivity,
						Severity: events.SevInfo,
						Detail:   name,
						Metadata: map[string]any{"device_id": id, "name": name},
					})
				}
			}
			for id, name := range prevUSB {
				if _, exists := curUSB[id]; !exists {
					batch = append(batch, protocol.AgentEvent{
						Action:   "device.usb.disconnected",
						Category: events.CatDeviceActivity,
						Severity: events.SevInfo,
						Detail:   name,
						Metadata: map[string]any{"device_id": id, "name": name},
					})
				}
			}
			prevUSB = curUSB

			// 2. Volumes / USB flash drives mounted or unmounted.
			curVols := snapshotVolumes()
			for mount, label := range curVols {
				if _, existed := prevVols[mount]; !existed {
					batch = append(batch, protocol.AgentEvent{
						Action:   "device.volume.mounted",
						Category: events.CatDeviceActivity,
						Severity: events.SevInfo,
						Detail:   label,
						Metadata: map[string]any{"mount": mount, "volume": label},
					})
				}
			}
			for mount, label := range prevVols {
				if _, exists := curVols[mount]; !exists {
					batch = append(batch, protocol.AgentEvent{
						Action:   "device.volume.unmounted",
						Category: events.CatDeviceActivity,
						Severity: events.SevInfo,
						Detail:   label,
						Metadata: map[string]any{"mount": mount, "volume": label},
					})
				}
			}
			prevVols = curVols

			// 3. Optical drive media loaded / ejected.
			curOptical := snapshotOptical()
			for id, status := range curOptical {
				if old, existed := prevOptical[id]; existed && old != status {
					act := "device.optical.ejected"
					if status == "loaded" {
						act = "device.optical.loaded"
					}
					batch = append(batch, protocol.AgentEvent{
						Action:   act,
						Category: events.CatDeviceActivity,
						Severity: events.SevInfo,
						Detail:   id,
						Metadata: map[string]any{"drive": id, "status": status},
					})
				}
			}
			prevOptical = curOptical

			// 4. User session login / logout.
			curSessions := snapshotUserSessions()
			for key, label := range curSessions {
				if _, existed := prevSessions[key]; !existed {
					batch = append(batch, protocol.AgentEvent{
						Action:   "device.session.login",
						Category: events.CatDeviceActivity,
						Severity: events.SevInfo,
						Detail:   label,
						Metadata: map[string]any{"session": key, "user": label},
					})
				}
			}
			for key, label := range prevSessions {
				if _, exists := curSessions[key]; !exists {
					batch = append(batch, protocol.AgentEvent{
						Action:   "device.session.logout",
						Category: events.CatDeviceActivity,
						Severity: events.SevInfo,
						Detail:   label,
						Metadata: map[string]any{"session": key, "user": label},
					})
				}
			}
			prevSessions = curSessions

			// 5. Notable user applications launched / closed (deduplicated by app name, capped per tick).
			curApps := snapshotUserApps()
			appEvents := 0
			for name, info := range curApps {
				if _, existed := prevApps[name]; !existed && appEvents < 10 {
					appEvents++
					batch = append(batch, protocol.AgentEvent{
						Action:   "device.app.launched",
						Category: events.CatDeviceActivity,
						Severity: events.SevInfo,
						Detail:   name,
						Metadata: map[string]any{"app": name, "pid": info.pid, "user": info.user},
					})
				}
			}
			for name, info := range prevApps {
				if _, exists := curApps[name]; !exists && appEvents < 10 {
					appEvents++
					batch = append(batch, protocol.AgentEvent{
						Action:   "device.app.closed",
						Category: events.CatDeviceActivity,
						Severity: events.SevInfo,
						Detail:   name,
						Metadata: map[string]any{"app": name, "pid": info.pid, "user": info.user},
					})
				}
			}
			prevApps = curApps

			// 6. Active foreground window switching.
			curWinApp, curWinTitle := getActiveWindowTitle()
			if (curWinTitle != "" || curWinApp != "") && (curWinApp != prevWinApp || curWinTitle != prevWinTitle) {
				detail := curWinTitle
				if curWinApp != "" && curWinTitle != "" {
					detail = curWinApp + ": " + curWinTitle
				} else if curWinApp != "" {
					detail = curWinApp
				}
				batch = append(batch, protocol.AgentEvent{
					Action:   "device.window.focus",
					Category: events.CatDeviceActivity,
					Severity: events.SevInfo,
					Detail:   detail,
					Metadata: map[string]any{"app": curWinApp, "title": curWinTitle},
				})
			}
			prevWinApp, prevWinTitle = curWinApp, curWinTitle

			// 7. Top-level open windows opened / closed.
			curWindows := snapshotOpenWindows()
			winEvents := 0
			for k, label := range curWindows {
				if _, existed := prevWindows[k]; !existed && winEvents < 8 {
					winEvents++
					batch = append(batch, protocol.AgentEvent{
						Action:   "device.window.opened",
						Category: events.CatDeviceActivity,
						Severity: events.SevInfo,
						Detail:   label,
						Metadata: map[string]any{"window": label},
					})
				}
			}
			for k, label := range prevWindows {
				if _, exists := curWindows[k]; !exists && winEvents < 8 {
					winEvents++
					batch = append(batch, protocol.AgentEvent{
						Action:   "device.window.closed",
						Category: events.CatDeviceActivity,
						Severity: events.SevInfo,
						Detail:   label,
						Metadata: map[string]any{"window": label},
					})
				}
			}
			if curWindows != nil {
				prevWindows = curWindows
			}

			// 8. Network adapter / IP address changes.
			curNet := snapshotNetworkAddrs()
			for k, addrs := range curNet {
				if prevAddrs, ok := prevNet[k]; !ok || prevAddrs != addrs {
					batch = append(batch, protocol.AgentEvent{
						Action:   "device.network.change",
						Category: events.CatDeviceActivity,
						Severity: events.SevInfo,
						Detail:   k + ": " + addrs,
						Metadata: map[string]any{"interface": k, "addresses": addrs},
					})
				}
			}
			for k, prevAddrs := range prevNet {
				if _, ok := curNet[k]; !ok {
					batch = append(batch, protocol.AgentEvent{
						Action:   "device.network.down",
						Category: events.CatDeviceActivity,
						Severity: events.SevWarn,
						Detail:   k + " disconnected (" + prevAddrs + ")",
						Metadata: map[string]any{"interface": k, "previous": prevAddrs},
					})
				}
			}
			prevNet = curNet

			// 9. Display connect / disconnect.
			curDisplays := snapshotDisplayNames()
			for id, name := range curDisplays {
				if _, ok := prevDisplays[id]; !ok {
					batch = append(batch, protocol.AgentEvent{
						Action:   "device.display.connected",
						Category: events.CatDeviceActivity,
						Severity: events.SevInfo,
						Detail:   name,
						Metadata: map[string]any{"display": name},
					})
				}
			}
			for id, name := range prevDisplays {
				if _, ok := curDisplays[id]; !ok {
					batch = append(batch, protocol.AgentEvent{
						Action:   "device.display.disconnected",
						Category: events.CatDeviceActivity,
						Severity: events.SevInfo,
						Detail:   name,
						Metadata: map[string]any{"display": name},
					})
				}
			}
			prevDisplays = curDisplays

			// Always attempt to flush spooled offline events + any new events,
			// deleting local spooled entries only after server acknowledgement.
			publishOrSpoolEvents(c, batch)
		}
	}()
}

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
		for _, d := range listDisplays() {
			out[fmt.Sprintf("%d", d.ID)] = fmt.Sprintf("%s (%dx%d)", d.Name, d.Width, d.Height)
		}
	})
	return out
}

func snapshotUSB() map[string]string {
	out := map[string]string{}
	safeProbe("usb", func() {
		hw := discoverHardware()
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
		hw := discoverHardware()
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
	sessions, _ := collectSessionReport()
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
