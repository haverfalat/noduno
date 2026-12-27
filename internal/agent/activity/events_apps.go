package activity

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/process"
	"noduno/internal/agent/collector"
	"noduno/internal/agent/screen"
	"noduno/internal/agent/sysmgmt"
	"noduno/pkg/core/events"
)

type procSnap struct {
	pid        int32
	ppid       int32
	parentName string
	name       string
	exe        string
	cmdline    string
	cwd        string
	user       string
	elevated   bool
	startedAt  time.Time
}

type appMonitor struct {
	curApp        string
	curTitle      string
	curExe        string
	curCmdline    string
	curPID        int32
	curStart      time.Time
	curBrowserTab string
	lastWindows   map[string]string
	lastProcs     map[int32]procSnap
	lastSoftware  map[string]string
	softInit      bool
}

func newAppMonitor() *appMonitor {
	return &appMonitor{
		lastWindows: collector.SnapshotOpenWindows(),
		lastProcs:   snapshotProcesses(nil),
	}
}

func (m *appMonitor) tickFocus(now time.Time, emit eventEmitFn) {
	if screen.IsHeadless() {
		return
	}
	app, title := collector.GetActiveWindowTitle()
	if app == "" && title == "" {
		return
	}
	if app != m.curApp {
		uname := currentUsername()
		if m.curApp != "" && !m.curStart.IsZero() {
			dur := max(1, int64(now.Sub(m.curStart).Seconds()))
			emit("app.defocus", m.curApp, events.SevInfo, map[string]any{
				"app":          m.curApp,
				"window_title": m.curTitle,
				"exe_path":     m.curExe,
				"cmdline":      m.curCmdline,
				"pid":          m.curPID,
				"duration_sec": dur,
				"username":     uname,
			})
		}
		pid, exe, cmdline := resolveProcessInfo(app)
		m.curApp, m.curTitle, m.curExe, m.curCmdline, m.curPID, m.curStart = app, title, exe, cmdline, pid, now
		emit("app.focus", app, events.SevInfo, map[string]any{
			"app":          app,
			"window_title": title,
			"exe_path":     exe,
			"cmdline":      cmdline,
			"pid":          pid,
			"username":     uname,
		})
		if browser, tab := parseBrowserTab(app, title); browser != "" && tab != "" {
			m.curBrowserTab = tab
			emit("browser.tab.switch", browser+": "+tab, events.SevInfo, map[string]any{
				"browser":   browser,
				"tab_title": tab,
				"exe_path":  exe,
				"username":  uname,
			})
		} else {
			m.curBrowserTab = ""
		}
	} else if title != m.curTitle {
		m.curTitle = title
		if browser, tab := parseBrowserTab(app, title); browser != "" && tab != "" && tab != m.curBrowserTab {
			m.curBrowserTab = tab
			emit("browser.tab.switch", browser+": "+tab, events.SevInfo, map[string]any{
				"browser":   browser,
				"tab_title": tab,
				"exe_path":  m.curExe,
				"username":  currentUsername(),
			})
		}
	}
}

func (m *appMonitor) tickWindows(emit eventEmitFn) {
	if screen.IsHeadless() {
		return
	}
	cur := collector.SnapshotOpenWindows()
	if cur == nil {
		return
	}
	emitted := 0
	for k, label := range cur {
		if _, existed := m.lastWindows[k]; !existed && emitted < 8 {
			emitted++
			emit("app.window.opened", label, events.SevInfo, map[string]any{"window": label})
		}
	}
	for k, label := range m.lastWindows {
		if _, exists := cur[k]; !exists && emitted < 8 {
			emitted++
			emit("app.window.closed", label, events.SevInfo, map[string]any{"window": label})
		}
	}
	m.lastWindows = cur
}

func (m *appMonitor) tickProcesses(emit eventEmitFn) {
	cur := snapshotProcesses(m.lastProcs)
	now := time.Now()
	emitted := 0
	for pid, p := range cur {
		if _, existed := m.lastProcs[pid]; !existed && emitted < 15 {
			emitted++
			emit("process.launched", p.name, events.SevInfo, map[string]any{
				"pid": pid, "ppid": p.ppid, "parent": p.parentName,
				"name": p.name, "exe_path": p.exe, "cmdline": p.cmdline,
				"cwd": p.cwd, "username": p.user, "elevated": p.elevated,
			})
		} else if existed {
			p.startedAt = m.lastProcs[pid].startedAt
			cur[pid] = p
		}
	}
	for pid, p := range m.lastProcs {
		if _, exists := cur[pid]; !exists && emitted < 15 {
			emitted++
			dur := max(1, int64(now.Sub(p.startedAt).Seconds()))
			emit("process.exited", p.name, events.SevInfo, map[string]any{
				"pid": pid, "name": p.name, "exe_path": p.exe,
				"username": p.user, "duration_sec": dur,
			})
		}
	}
	m.lastProcs = cur
}

func (m *appMonitor) tickSoftware(emit eventEmitFn) {
	cur := snapshotInstalledSoftware()
	if len(cur) == 0 {
		return
	}
	if !m.softInit {
		m.lastSoftware = cur
		m.softInit = true
		return
	}
	emitted := 0
	for name, ver := range cur {
		if prev, existed := m.lastSoftware[name]; !existed && emitted < 20 {
			emitted++
			emit("software.installed", fmt.Sprintf("%s %s", name, ver), events.SevInfo, map[string]any{
				"name": name, "version": ver,
			})
		} else if existed && prev != ver && emitted < 20 {
			emitted++
			emit("software.updated", fmt.Sprintf("%s (%s -> %s)", name, prev, ver), events.SevInfo, map[string]any{
				"name": name, "old_version": prev, "new_version": ver,
			})
		}
	}
	for name, ver := range m.lastSoftware {
		if _, exists := cur[name]; !exists && emitted < 20 {
			emitted++
			emit("software.uninstalled", name, events.SevInfo, map[string]any{
				"name": name, "version": ver,
			})
		}
	}
	m.lastSoftware = cur
}

func snapshotProcesses(prev map[int32]procSnap) map[int32]procSnap {
	out := make(map[int32]procSnap, len(prev))
	procs, err := process.Processes()
	if err != nil {
		return out
	}
	names := make(map[int32]string, len(procs))
	now := time.Now()
	for _, p := range procs {
		if existing, ok := prev[p.Pid]; ok {
			names[p.Pid] = existing.name
			out[p.Pid] = existing
			continue
		}
		n, err := p.Name()
		if err != nil || n == "" {
			continue
		}
		names[p.Pid] = n
		ppid, _ := p.Ppid()
		exe, _ := p.Exe()
		cmdline, _ := p.Cmdline()
		if len(cmdline) > 512 {
			cmdline = cmdline[:512] + "..."
		}
		cwd, _ := p.Cwd()
		usr, _ := p.Username()
		out[p.Pid] = procSnap{
			pid:       p.Pid,
			ppid:      ppid,
			name:      n,
			exe:       exe,
			cmdline:   cmdline,
			cwd:       cwd,
			user:      usr,
			elevated:  isElevatedUser(usr),
			startedAt: now,
		}
	}
	for pid, s := range out {
		if s.parentName == "" {
			if pn, ok := names[s.ppid]; ok {
				s.parentName = pn
				out[pid] = s
			}
		}
	}
	return out
}

func snapshotInstalledSoftware() map[string]string {
	out := map[string]string{}
	switch runtime.GOOS {
	case "windows":
		for _, root := range []string{
			`HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`,
			`HKLM\SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall`,
		} {
			k, err := sysmgmt.ListRegistryKey(root)
			if err != nil || k == nil {
				continue
			}
			for _, sub := range k.Subkeys {
				sk, err := sysmgmt.ListRegistryKey(root + `\` + sub)
				if err != nil || sk == nil {
					continue
				}
				var name, ver string
				for _, v := range sk.Values {
					if strings.EqualFold(v.Name, "DisplayName") {
						name = strings.TrimSpace(v.Data)
					} else if strings.EqualFold(v.Name, "DisplayVersion") {
						ver = strings.TrimSpace(v.Data)
					}
				}
				if name != "" {
					out[name] = ver
				}
			}
		}
	case "linux":
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		for _, spec := range [][]string{
			{"dpkg-query", "-W", "-f=${Package}\t${Version}\n"},
			{"rpm", "-qa", "--qf", "%{NAME}\t%{VERSION}\n"},
			{"pacman", "-Q"},
		} {
			if _, err := exec.LookPath(spec[0]); err != nil {
				continue
			}
			b, err := exec.CommandContext(ctx, spec[0], spec[1:]...).Output()
			if err != nil || len(b) == 0 {
				continue
			}
			for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
				fields := strings.Fields(line)
				if len(fields) >= 2 {
					out[fields[0]] = fields[1]
				}
			}
			break
		}
	case "darwin":
		if entries, err := os.ReadDir("/Applications"); err == nil {
			for _, e := range entries {
				if strings.HasSuffix(e.Name(), ".app") {
					out[strings.TrimSuffix(e.Name(), ".app")] = "installed"
				}
			}
		}
	}
	return out
}

func isElevatedUser(u string) bool {
	low := strings.ToLower(strings.TrimSpace(u))
	return low == "root" || low == "nt authority\\system" || strings.HasSuffix(low, "\\system") || strings.HasSuffix(low, "\\administrator")
}

func resolveProcessInfo(appName string) (int32, string, string) {
	want := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(appName), ".exe"))
	if want == "" {
		return 0, "", ""
	}
	procs, err := process.Processes()
	if err != nil {
		return 0, "", ""
	}
	for _, p := range procs {
		n, err := p.Name()
		if err != nil {
			continue
		}
		if strings.ToLower(strings.TrimSuffix(n, ".exe")) == want {
			exe, _ := p.Exe()
			cmd, _ := p.Cmdline()
			if len(cmd) > 512 {
				cmd = cmd[:512] + "..."
			}
			return p.Pid, exe, cmd
		}
	}
	return 0, "", ""
}

func parseBrowserTab(app, title string) (string, string) {
	lowApp := strings.ToLower(app)
	lowTitle := strings.ToLower(title)
	browsers := []struct {
		key    string
		name   string
		suffix []string
	}{
		{"chrome", "Chrome", []string{" - google chrome", " - chromium"}},
		{"msedge", "Edge", []string{" - microsoft edge", " - edge"}},
		{"firefox", "Firefox", []string{" — mozilla firefox", " - mozilla firefox", " - firefox"}},
		{"brave", "Brave", []string{" - brave"}},
		{"opera", "Opera", []string{" - opera"}},
		{"vivaldi", "Vivaldi", []string{" - vivaldi"}},
		{"arc", "Arc", []string{" - arc"}},
		{"safari", "Safari", []string{" - safari"}},
		{"chromium", "Chromium", []string{" - chromium"}},
		{"zen", "Zen", []string{" — zen browser", " - zen browser"}},
		{"librewolf", "LibreWolf", []string{" — librewolf", " - librewolf"}},
	}
	for _, b := range browsers {
		if strings.Contains(lowApp, b.key) {
			tab := strings.TrimSpace(title)
			for _, suf := range b.suffix {
				if strings.HasSuffix(lowTitle, suf) {
					tab = strings.TrimSpace(title[:len(title)-len(suf)])
					break
				}
			}
			return b.name, tab
		}
	}
	return "", ""
}
