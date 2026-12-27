package activity

import (
	"fmt"
	"net"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/process"

	"noduno/internal/agent/collector"
	"noduno/internal/agent/diag"
	"noduno/internal/agent/ipc"
	"noduno/internal/agent/screen"
	"noduno/internal/agent/sysmgmt"
	"noduno/pkg/client"
	"noduno/pkg/core/configuration"
	"noduno/pkg/core/events"
	"noduno/pkg/protocol"
)

type eventFlags struct {
	network  bool
	hardware bool
	system   bool
	session  bool
	app      bool
	security bool
}

type eventMonitor struct {
	mu      sync.RWMutex
	client  client.Client
	flags   eventFlags
	bufMu   sync.Mutex
	pending []protocol.AgentEvent
}

func newEventMonitor(c client.Client, cfg protocol.AgentConfig) *eventMonitor {
	em := &eventMonitor{client: c}
	em.Apply(cfg)
	go em.run()
	return em
}

func (e *eventMonitor) Apply(cfg protocol.AgentConfig) {
	e.mu.Lock()
	e.flags = eventFlags{
		network:  configuration.BoolOrDefault(cfg.LogNetworkEvents, true),
		hardware: configuration.BoolOrDefault(cfg.LogHardwareEvents, true),
		system:   configuration.BoolOrDefault(cfg.LogSystemEvents, true),
		session:  configuration.BoolOrDefault(cfg.LogSessionEvents, true),
		app:      configuration.BoolOrDefault(cfg.LogAppEvents, true),
		security: configuration.BoolOrDefault(cfg.LogSecurityEvents, true),
	}
	e.mu.Unlock()
}

func (e *eventMonitor) currentFlags() eventFlags {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.flags
}

func (e *eventMonitor) emit(action, detail, severity string, meta map[string]any) {
	if severity == "" {
		severity = events.SevInfo
	}
	e.bufMu.Lock()
	e.pending = append(e.pending, protocol.AgentEvent{
		Action:   action,
		Detail:   detail,
		Category: events.CatDeviceActivity,
		Severity: severity,
		Metadata: meta,
	})
	shouldFlush := len(e.pending) >= 40
	e.bufMu.Unlock()
	if shouldFlush {
		e.flush()
	}
}

func (e *eventMonitor) flush() {
	e.bufMu.Lock()
	if len(e.pending) == 0 {
		e.bufMu.Unlock()
		return
	}
	batch := e.pending
	e.pending = nil
	e.bufMu.Unlock()
	for len(batch) > 0 {
		n := min(len(batch), 40)
		diag.PublishOrSpoolEvents(e.client, batch[:n])
		batch = batch[n:]
	}
}

func (e *eventMonitor) run() {
	// Startup / boot telemetry
	if e.currentFlags().system {
		hostname, _ := os.Hostname()
		meta := map[string]any{"os": runtime.GOOS, "arch": runtime.GOARCH, "host": hostname}
		if info, err := host.Info(); err == nil {
			meta["boot_time"] = time.Unix(int64(info.BootTime), 0).UTC().Format(time.RFC3339)
			meta["uptime_sec"] = info.Uptime
			meta["platform"] = info.Platform
		}
		e.emit("system.startup", hostname, events.SevInfo, meta)
	}

	// Baselines (do not flood audit log on initial snapshot)
	lastSSID := currentWifiSSID()
	lastIfaces := snapshotIfaces()
	lastUSB := snapshotUSB()
	lastAC := snapshotAC()
	lastDisplays := snapshotDisplays()
	lastVolumes := snapshotVolumes()
	lastSessions := snapshotSessions()
	lastServices := snapshotServices()

	var curApp, curTitle, curExe, curBrowserTab string
	var curPID int32
	var curStart time.Time

	lastWall := time.Now()
	flushTick := time.NewTicker(4 * time.Second)
	fastTick := time.NewTicker(1 * time.Second)
	medTick := time.NewTicker(8 * time.Second)
	slowTick := time.NewTicker(60 * time.Second)
	defer flushTick.Stop()
	defer fastTick.Stop()
	defer medTick.Stop()
	defer slowTick.Stop()

	for {
		select {
		case <-flushTick.C:
			e.flush()

		case now := <-fastTick.C:
			fl := e.currentFlags()
			// Sleep/wake detection: wall-clock jumped ahead of 1s tick by > 30s
			if fl.system {
				wallDelta := now.Unix() - lastWall.Unix()
				if wallDelta > 30 {
					e.emit("system.wake", fmt.Sprintf("resumed after %ds", wallDelta), events.SevInfo, map[string]any{
						"slept_sec": wallDelta,
					})
				}
			}
			lastWall = now

			// App focus/defocus + executable launch path + browser tab switches
			if fl.app && !screen.IsHeadless() {
				app, title := collector.GetActiveWindowTitle()
				if app != "" || title != "" {
					if app != curApp {
						uname := currentUsername()
						if curApp != "" && !curStart.IsZero() {
							dur := max(1, int64(now.Sub(curStart).Seconds()))
							e.emit("app.defocus", curApp, events.SevInfo, map[string]any{
								"app":          curApp,
								"window_title": curTitle,
								"exe_path":     curExe,
								"pid":          curPID,
								"duration_sec": dur,
								"username":     uname,
							})
						}
						pid, exe := resolveProcessExe(app)
						curApp, curTitle, curExe, curPID, curStart = app, title, exe, pid, now
						e.emit("app.focus", app, events.SevInfo, map[string]any{
							"app":          app,
							"window_title": title,
							"exe_path":     exe,
							"pid":          pid,
							"username":     uname,
						})
						if browser, tab := parseBrowserTab(app, title); browser != "" && tab != "" {
							curBrowserTab = tab
							e.emit("browser.tab.switch", browser+": "+tab, events.SevInfo, map[string]any{
								"browser":   browser,
								"tab_title": tab,
								"exe_path":  exe,
								"username":  uname,
							})
						} else {
							curBrowserTab = ""
						}
					} else if title != curTitle {
						curTitle = title
						if browser, tab := parseBrowserTab(app, title); browser != "" && tab != "" && tab != curBrowserTab {
							curBrowserTab = tab
							e.emit("browser.tab.switch", browser+": "+tab, events.SevInfo, map[string]any{
								"browser":   browser,
								"tab_title": tab,
								"exe_path":  curExe,
								"username":  currentUsername(),
							})
						}
					}
				}
			}

		case <-medTick.C:
			fl := e.currentFlags()
			if fl.network {
				ssid := currentWifiSSID()
				if ssid != lastSSID {
					switch {
					case lastSSID == "" && ssid != "":
						e.emit("network.wifi.connected", ssid, events.SevInfo, map[string]any{"ssid": ssid})
					case lastSSID != "" && ssid == "":
						e.emit("network.wifi.disconnected", lastSSID, events.SevInfo, map[string]any{"old_ssid": lastSSID})
					default:
						e.emit("network.wifi.switched", lastSSID+" -> "+ssid, events.SevInfo, map[string]any{"old_ssid": lastSSID, "new_ssid": ssid})
					}
					lastSSID = ssid
				}
				curIfaces := snapshotIfaces()
				diffIfaces(lastIfaces, curIfaces, e.emit)
				lastIfaces = curIfaces
			}

			if fl.hardware {
				curUSB := snapshotUSB()
				for id, dev := range curUSB {
					if _, existed := lastUSB[id]; !existed {
						e.emit("hardware.usb.connected", usbLabel(dev), events.SevInfo, map[string]any{
							"id": dev.ID, "name": dev.Name, "vendor": dev.Vendor, "product": dev.Product,
						})
					}
				}
				for id, dev := range lastUSB {
					if _, exists := curUSB[id]; !exists {
						e.emit("hardware.usb.disconnected", usbLabel(dev), events.SevInfo, map[string]any{
							"id": dev.ID, "name": dev.Name, "vendor": dev.Vendor, "product": dev.Product,
						})
					}
				}
				lastUSB = curUSB

				curAC := snapshotAC()
				if lastAC.known && curAC.known && curAC.online != lastAC.online {
					if curAC.online {
						e.emit("hardware.power.ac_connected", fmt.Sprintf("battery %d%%", curAC.percent), events.SevInfo, map[string]any{"battery_pct": curAC.percent})
					} else {
						e.emit("hardware.power.ac_disconnected", fmt.Sprintf("battery %d%%", curAC.percent), events.SevInfo, map[string]any{"battery_pct": curAC.percent})
					}
				}
				lastAC = curAC

				curDisp := snapshotDisplays()
				for k, d := range curDisp {
					if _, ok := lastDisplays[k]; !ok {
						e.emit("hardware.display.connected", fmt.Sprintf("%s (%dx%d)", d.Name, d.Width, d.Height), events.SevInfo, map[string]any{
							"name": d.Name, "width": d.Width, "height": d.Height,
						})
					}
				}
				for k, d := range lastDisplays {
					if _, ok := curDisp[k]; !ok {
						e.emit("hardware.display.disconnected", d.Name, events.SevInfo, map[string]any{"name": d.Name})
					}
				}
				lastDisplays = curDisp

				curVols := snapshotVolumes()
				for mp, v := range curVols {
					if _, ok := lastVolumes[mp]; !ok {
						e.emit("hardware.volume.mounted", mp, events.SevInfo, map[string]any{"mount": mp, "device": v.Device, "fs": v.Fstype})
					}
				}
				for mp, v := range lastVolumes {
					if _, ok := curVols[mp]; !ok {
						e.emit("hardware.volume.unmounted", mp, events.SevInfo, map[string]any{"mount": mp, "device": v.Device})
					}
				}
				lastVolumes = curVols
			}

			if fl.session {
				curSess := snapshotSessions()
				diffSessions(lastSessions, curSess, e.emit)
				lastSessions = curSess
			}

		case <-slowTick.C:
			if e.currentFlags().security {
				curSvcs := snapshotServices()
				for name, st := range curSvcs {
					if prev, ok := lastServices[name]; ok && prev != st {
						sev := events.SevInfo
						if st == "failed" {
							sev = events.SevWarn
						}
						e.emit("security.service."+st, name, sev, map[string]any{
							"service": name, "prev_status": prev, "status": st,
						})
					}
				}
				lastServices = curSvcs
			}
		}
	}
}

type ifaceSnap struct {
	up    bool
	addrs string
}

func snapshotIfaces() map[string]ifaceSnap {
	out := map[string]ifaceSnap{}
	ifaces, err := net.Interfaces()
	if err != nil {
		return out
	}
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		var list []string
		for _, a := range addrs {
			list = append(list, a.String())
		}
		sort.Strings(list)
		out[ifc.Name] = ifaceSnap{
			up:    ifc.Flags&net.FlagUp != 0,
			addrs: strings.Join(list, ", "),
		}
	}
	return out
}

func diffIfaces(prev, cur map[string]ifaceSnap, emit func(string, string, string, map[string]any)) {
	for name, c := range cur {
		p, existed := prev[name]
		if !existed {
			if c.up {
				emit("network.interface.up", name, events.SevInfo, map[string]any{"interface": name, "addresses": c.addrs})
			}
			continue
		}
		if c.up != p.up {
			act := "network.interface.down"
			if c.up {
				act = "network.interface.up"
			}
			emit(act, name, events.SevInfo, map[string]any{"interface": name, "addresses": c.addrs})
		} else if c.addrs != p.addrs && c.addrs != "" {
			emit("network.ip.changed", name+": "+c.addrs, events.SevInfo, map[string]any{
				"interface": name, "old_addresses": p.addrs, "addresses": c.addrs,
			})
		}
	}
	for name, p := range prev {
		if _, exists := cur[name]; !exists && p.up {
			emit("network.interface.down", name, events.SevInfo, map[string]any{"interface": name})
		}
	}
}

func snapshotUSB() map[string]protocol.USBDevice {
	out := map[string]protocol.USBDevice{}
	for _, d := range sysmgmt.DiscoverHardware().USB {
		k := d.ID
		if k == "" {
			k = d.Name
		}
		if k != "" {
			out[k] = d
		}
	}
	return out
}

func usbLabel(d protocol.USBDevice) string {
	if d.Product != "" && d.Vendor != "" {
		return d.Vendor + " " + d.Product
	}
	if d.Name != "" {
		return d.Name
	}
	return d.ID
}

type acSnap struct {
	known   bool
	online  bool
	percent int
}

func snapshotAC() acSnap {
	b := sysmgmt.DiscoverHardware().Battery
	if b == nil || b.ACOnline == nil {
		return acSnap{}
	}
	return acSnap{known: true, online: *b.ACOnline, percent: b.Percent}
}

func snapshotDisplays() map[string]protocol.Display {
	out := map[string]protocol.Display{}
	if screen.IsHeadless() {
		return out
	}
	for _, d := range screen.ListDisplays() {
		k := fmt.Sprintf("%s:%dx%d", d.Name, d.Width, d.Height)
		out[k] = d
	}
	return out
}

func snapshotVolumes() map[string]disk.PartitionStat {
	out := map[string]disk.PartitionStat{}
	parts, err := disk.Partitions(false)
	if err != nil {
		return out
	}
	for _, p := range parts {
		if p.Mountpoint != "" {
			out[p.Mountpoint] = p
		}
	}
	return out
}

func snapshotSessions() map[string]protocol.UserSessionInfo {
	out := map[string]protocol.UserSessionInfo{}
	sessions, _ := ipc.CollectSessionReport()
	for _, s := range sessions {
		if s.Username == "" || isMachineAccount(s.Username) {
			continue
		}
		k := fmt.Sprintf("%d:%s", s.SessionID, s.Username)
		out[k] = s
	}
	return out
}

func diffSessions(prev, cur map[string]protocol.UserSessionInfo, emit func(string, string, string, map[string]any)) {
	for k, s := range cur {
		p, existed := prev[k]
		if !existed {
			emit("session.user.login", s.Username, events.SevInfo, map[string]any{
				"username": s.Username, "session_id": s.SessionID, "state": s.State,
			})
			continue
		}
		if s.Active != p.Active || !strings.EqualFold(s.State, p.State) {
			act := "session.screen.unlocked"
			if !s.Active || strings.Contains(strings.ToLower(s.State), "lock") || strings.Contains(strings.ToLower(s.State), "disc") {
				act = "session.screen.locked"
			}
			emit(act, s.Username, events.SevInfo, map[string]any{
				"username": s.Username, "session_id": s.SessionID, "prev_state": p.State, "state": s.State,
			})
		}
	}
	for k, s := range prev {
		if _, exists := cur[k]; !exists {
			emit("session.user.logout", s.Username, events.SevInfo, map[string]any{
				"username": s.Username, "session_id": s.SessionID,
			})
		}
	}
}

func snapshotServices() map[string]string {
	out := map[string]string{}
	svcs, err := sysmgmt.ListServices()
	if err != nil {
		return out
	}
	for _, s := range svcs {
		out[s.Name] = s.Status
	}
	return out
}

func resolveProcessExe(appName string) (int32, string) {
	if appName == "" {
		return 0, ""
	}
	target := strings.ToLower(strings.TrimSuffix(appName, ".exe"))
	procs, err := process.Processes()
	if err != nil {
		return 0, ""
	}
	for _, p := range procs {
		n, err := p.Name()
		if err != nil {
			continue
		}
		if strings.ToLower(strings.TrimSuffix(n, ".exe")) == target {
			exe, _ := p.Exe()
			return p.Pid, exe
		}
	}
	return 0, ""
}

func parseBrowserTab(appName, title string) (string, string) {
	if title == "" {
		return "", ""
	}
	low := strings.ToLower(strings.TrimSuffix(appName, ".exe"))
	browsers := []struct {
		match    string
		label    string
		suffixes []string
	}{
		{"chrome", "Chrome", []string{" - Google Chrome", " - Chromium"}},
		{"chromium", "Chromium", []string{" - Chromium"}},
		{"msedge", "Edge", []string{" - Microsoft​ Edge", " - Microsoft Edge", " - Edge"}},
		{"firefox", "Firefox", []string{" — Mozilla Firefox", " - Mozilla Firefox", " - Firefox"}},
		{"brave", "Brave", []string{" - Brave"}},
		{"opera", "Opera", []string{" - Opera"}},
		{"vivaldi", "Vivaldi", []string{" - Vivaldi"}},
		{"safari", "Safari", []string{" - Safari"}},
		{"arc", "Arc", []string{" - Arc"}},
		{"zen", "Zen", []string{" — Zen Browser", " - Zen Browser"}},
		{"waterfox", "Waterfox", []string{" — Waterfox", " - Waterfox"}},
	}
	for _, b := range browsers {
		if strings.Contains(low, b.match) {
			clean := strings.TrimSpace(title)
			for _, suf := range b.suffixes {
				clean = strings.TrimSuffix(clean, suf)
			}
			return b.label, strings.TrimSpace(clean)
		}
	}
	return "", ""
}
