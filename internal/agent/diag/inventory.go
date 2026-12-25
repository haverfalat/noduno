package diag

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"noduno/pkg/protocol"
)

func ListInstalledApps() []protocol.InstalledApp {
	var apps []protocol.InstalledApp
	switch runtime.GOOS {
	case "darwin":
		entries, _ := os.ReadDir("/Applications")
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".app") {
				apps = append(apps, protocol.InstalledApp{
					Name:     strings.TrimSuffix(e.Name(), ".app"),
					Location: filepath.Join("/Applications", e.Name()),
				})
			}
		}
	case "windows":
		return listWindowsInstalledApps()
	case "linux":
		if out, err := exec.Command("dpkg-query", "-W", "-f=${Package}\t${Version}\n").Output(); err == nil {
			for _, line := range strings.Split(string(out), "\n") {
				p := strings.SplitN(line, "\t", 2)
				if len(p) == 2 && p[0] != "" {
					apps = append(apps, protocol.InstalledApp{Name: p[0], Version: p[1]})
					if len(apps) >= 300 {
						break
					}
				}
			}
		}
	}
	return apps
}

func ListStartupItems() []protocol.StartupItem {
	var items []protocol.StartupItem
	switch runtime.GOOS {
	case "darwin":
		dirs := []struct{ dir, scope string }{
			{"/Library/LaunchDaemons", "System Daemon"},
			{"/Library/LaunchAgents", "System Agent"},
		}
		if home, err := os.UserHomeDir(); err == nil {
			dirs = append(dirs, struct{ dir, scope string }{filepath.Join(home, "Library", "LaunchAgents"), "User Agent"})
		}
		for _, d := range dirs {
			entries, _ := os.ReadDir(d.dir)
			for _, e := range entries {
				if strings.HasSuffix(e.Name(), ".plist") {
					items = append(items, protocol.StartupItem{
						Name:    strings.TrimSuffix(e.Name(), ".plist"),
						Command: filepath.Join(d.dir, e.Name()),
						Scope:   d.scope,
						Enabled: true,
					})
				}
			}
		}
	case "windows":
		return listWindowsStartupItems()
	case "linux":
		if out, err := exec.Command("systemctl", "list-unit-files", "--state=enabled", "--no-pager", "--no-legend").Output(); err == nil {
			for _, line := range strings.Split(string(out), "\n") {
				f := strings.Fields(line)
				if len(f) >= 2 {
					items = append(items, protocol.StartupItem{Name: f[0], Scope: "systemd", Enabled: true})
				}
			}
		}
	}
	return items
}

func ListScheduledTasks() []protocol.ScheduledTask {
	var tasks []protocol.ScheduledTask
	switch runtime.GOOS {
	case "darwin":
		if out, err := exec.Command("crontab", "-l").Output(); err == nil {
			for _, line := range strings.Split(string(out), "\n") {
				t := strings.TrimSpace(line)
				if t != "" && !strings.HasPrefix(t, "#") {
					tasks = append(tasks, protocol.ScheduledTask{Name: "cron", Schedule: t, Status: "active"})
				}
			}
		}
	case "windows":
		if out, err := exec.Command("powershell", "-NoProfile", "-Command",
			`Get-ScheduledTask | Select-Object -First 150 TaskName,State,TaskPath | ConvertTo-Json -Compress`).Output(); err == nil {
			var raw []struct {
				TaskName, TaskPath string
				State              int
			}
			_ = json.Unmarshal(out, &raw)
			for _, r := range raw {
				st := "Ready"
				if r.State == 1 {
					st = "Disabled"
				} else if r.State == 4 {
					st = "Running"
				}
				tasks = append(tasks, protocol.ScheduledTask{Name: r.TaskName, Command: r.TaskPath, Status: st})
			}
		}
	case "linux":
		if out, err := exec.Command("systemctl", "list-timers", "--all", "--no-pager", "--no-legend").Output(); err == nil {
			for _, line := range strings.Split(string(out), "\n") {
				t := strings.TrimSpace(line)
				if t != "" {
					tasks = append(tasks, protocol.ScheduledTask{Name: "systemd-timer", Schedule: t, Status: "active"})
				}
			}
		}
	}
	return tasks
}

func ListEventLogs() []protocol.EventLogEntry {
	var logs []protocol.EventLogEntry
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	switch runtime.GOOS {
	case "darwin":
		out, err := exec.CommandContext(ctx, "log", "show", "--last", "5m", "--style", "ndjson").Output()
		if err == nil {
			lines := strings.Split(string(out), "\n")
			start := max(0, len(lines)-150)
			for _, line := range lines[start:] {
				t := strings.TrimSpace(line)
				if !strings.HasPrefix(t, "{") {
					continue
				}
				var ev struct {
					Timestamp    string `json:"timestamp"`
					MessageType  string `json:"messageType"`
					Subsystem    string `json:"subsystem"`
					ProcessPath  string `json:"processImagePath"`
					EventMessage string `json:"eventMessage"`
				}
				if json.Unmarshal([]byte(t), &ev) == nil && ev.EventMessage != "" {
					src := ev.Subsystem
					if src == "" {
						src = filepath.Base(ev.ProcessPath)
					}
					lvl := ev.MessageType
					if lvl == "" {
						lvl = "Default"
					}
					logs = append(logs, protocol.EventLogEntry{Time: ev.Timestamp, Level: lvl, Source: src, Message: ev.EventMessage})
				}
			}
		}
	case "windows":
		out, err := exec.CommandContext(ctx, "powershell", "-NoProfile", "-Command",
			`Get-WinEvent -LogName System,Application -MaxEvents 120 -ErrorAction SilentlyContinue | Select-Object Id,LogName,TimeCreated,LevelDisplayName,ProviderName,Message | ConvertTo-Json -Compress`).Output()
		if err == nil {
			var raw []struct {
				Id                                                            int
				LogName, TimeCreated, LevelDisplayName, ProviderName, Message string
			}
			_ = json.Unmarshal(out, &raw)
			for _, r := range raw {
				src := fmt.Sprintf("[%s #%d] %s", r.LogName, r.Id, r.ProviderName)
				logs = append(logs, protocol.EventLogEntry{Time: r.TimeCreated, Level: r.LevelDisplayName, Source: src, Message: r.Message})
			}
		}
	case "linux":
		out, err := exec.CommandContext(ctx, "journalctl", "-n", "120", "--no-pager", "-o", "json").Output()
		if err == nil {
			for _, line := range strings.Split(string(out), "\n") {
				t := strings.TrimSpace(line)
				if !strings.HasPrefix(t, "{") {
					continue
				}
				var j map[string]any
				if json.Unmarshal([]byte(t), &j) == nil {
					msg, _ := j["MESSAGE"].(string)
					unit, _ := j["_SYSTEMD_UNIT"].(string)
					if unit == "" {
						unit, _ = j["SYSLOG_IDENTIFIER"].(string)
					}
					prio, _ := j["PRIORITY"].(string)
					lvl := "INFO"
					switch prio {
					case "0", "1", "2":
						lvl = "CRITICAL"
					case "3":
						lvl = "ERROR"
					case "4":
						lvl = "WARN"
					}
					if msg != "" {
						logs = append(logs, protocol.EventLogEntry{Time: "journald", Level: lvl, Source: unit, Message: msg})
					}
				}
			}
		}
	}
	return logs
}
