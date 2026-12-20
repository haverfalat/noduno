package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	psnet "github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/process"
	"noduno/internal/protocol"
)

func listNetConnections() []protocol.NetConnection {
	conns, err := psnet.Connections("all")
	if err != nil {
		return nil
	}
	procNames := map[int32]string{}
	out := make([]protocol.NetConnection, 0, min(len(conns), 250))
	for _, c := range conns {
		if len(out) >= 250 {
			break
		}
		proto := "TCP"
		if c.Type == 2 {
			proto = "UDP"
		}
		pname := ""
		if c.Pid > 0 {
			if n, ok := procNames[c.Pid]; ok {
				pname = n
			} else if p, err := process.NewProcess(c.Pid); err == nil {
				pname, _ = p.Name()
				procNames[c.Pid] = pname
			}
		}
		out = append(out, protocol.NetConnection{
			Proto:  proto,
			Local:  fmt.Sprintf("%s:%d", c.Laddr.IP, c.Laddr.Port),
			Remote: fmt.Sprintf("%s:%d", c.Raddr.IP, c.Raddr.Port),
			State:  c.Status,
			PID:    c.Pid,
			Proc:   pname,
		})
	}
	return out
}

func runNetDiag(tool, target string) (string, error) {
	target = strings.TrimSpace(target)
	if target == "" || strings.HasPrefix(target, "-") || strings.ContainsAny(target, ";&|`$") {
		return "", fmt.Errorf("invalid diagnostic target")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	switch tool {
	case "dns":
		addrs, err := net.DefaultResolver.LookupHost(ctx, target)
		if err != nil {
			return "", err
		}
		return "Resolved " + target + ":\n" + strings.Join(addrs, "\n"), nil
	case "ping":
		var cmd *exec.Cmd
		if runtime.GOOS == "windows" {
			cmd = exec.CommandContext(ctx, "ping", "-n", "4", target)
		} else {
			cmd = exec.CommandContext(ctx, "ping", "-c", "4", target)
		}
		out, err := cmd.CombinedOutput()
		return string(out), err
	case "traceroute":
		var cmd *exec.Cmd
		if runtime.GOOS == "windows" {
			cmd = exec.CommandContext(ctx, "tracert", "-d", "-h", "15", target)
		} else {
			cmd = exec.CommandContext(ctx, "traceroute", "-n", "-m", "15", target)
		}
		out, err := cmd.CombinedOutput()
		return string(out), err
	default:
		return "", fmt.Errorf("unknown diagnostic tool: %s", tool)
	}
}

func checkSecurityStatus() protocol.SecurityStatus {
	st := protocol.SecurityStatus{Firewall: "Unknown", AV: "Unknown", Updates: "Unknown"}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	switch runtime.GOOS {
	case "darwin":
		if out, err := exec.CommandContext(ctx, "/usr/libexec/ApplicationFirewall/socketfilterfw", "--getglobalstate").Output(); err == nil {
			st.Firewall = strings.TrimSpace(string(out))
		}
		if out, err := exec.CommandContext(ctx, "csrutil", "status").Output(); err == nil {
			st.AV = strings.TrimSpace(string(out))
		}
		st.Updates = "macOS Software Update managed"
	case "windows":
		if out, err := exec.CommandContext(ctx, "powershell", "-NoProfile", "-Command",
			"(Get-NetFirewallProfile | Select-Object Name,Enabled | ConvertTo-Json -Compress)").Output(); err == nil {
			st.Firewall = strings.TrimSpace(string(out))
		}
		if out, err := exec.CommandContext(ctx, "powershell", "-NoProfile", "-Command",
			"(Get-MpComputerStatus | Select-Object AntivirusEnabled,RealTimeProtectionEnabled | ConvertTo-Json -Compress)").Output(); err == nil {
			st.AV = strings.TrimSpace(string(out))
		}
		st.Updates = "Windows Update managed"
	case "linux":
		if out, err := exec.CommandContext(ctx, "ufw", "status").Output(); err == nil {
			st.Firewall = strings.TrimSpace(string(out))
		} else {
			st.Firewall = "iptables/nftables"
		}
		st.AV = "Linux LSM/AppArmor"
		st.Updates = "Package manager"
	}
	return st
}

func listInstalledApps() []protocol.InstalledApp {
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
		out, err := exec.Command("powershell", "-NoProfile", "-Command",
			`Get-ItemProperty HKLM:\Software\Microsoft\Windows\CurrentVersion\Uninstall\* | Where-Object {$_.DisplayName} | Select-Object DisplayName,DisplayVersion,Publisher | ConvertTo-Json -Compress`).Output()
		if err == nil {
			var items []struct{ DisplayName, DisplayVersion, Publisher string }
			_ = json.Unmarshal(out, &items)
			for _, it := range items {
				apps = append(apps, protocol.InstalledApp{Name: it.DisplayName, Version: it.DisplayVersion, Publisher: it.Publisher})
			}
		}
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

func listStartupItems() []protocol.StartupItem {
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
		out, err := exec.Command("powershell", "-NoProfile", "-Command",
			`Get-CimInstance Win32_StartupCommand | Select-Object Name,Command,Location | ConvertTo-Json -Compress`).Output()
		if err == nil {
			var raw []struct{ Name, Command, Location string }
			_ = json.Unmarshal(out, &raw)
			for _, r := range raw {
				items = append(items, protocol.StartupItem{Name: r.Name, Command: r.Command, Scope: r.Location, Enabled: true})
			}
		}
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

func listScheduledTasks() []protocol.ScheduledTask {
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

func listEventLogs() []protocol.EventLogEntry {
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
				Id                                                          int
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

func runPowerAction(action string) error {
	switch runtime.GOOS {
	case "darwin":
		switch action {
		case "restart":
			return exec.Command("shutdown", "-r", "+0").Start()
		case "shutdown":
			return exec.Command("shutdown", "-h", "+0").Start()
		case "sleep":
			return exec.Command("pmset", "sleepnow").Start()
		default:
			return fmt.Errorf("unsupported power action on macOS: %s", action)
		}
	case "windows":
		switch action {
		case "restart":
			return exec.Command("shutdown", "/r", "/t", "5").Start()
		case "shutdown":
			return exec.Command("shutdown", "/s", "/t", "5").Start()
		case "sleep":
			return exec.Command("rundll32.exe", "powrprof.dll,SetSuspendState", "0,1,0").Start()
		case "hibernate":
			return exec.Command("shutdown", "/h").Start()
		default:
			return fmt.Errorf("unsupported power action: %s", action)
		}
	case "linux":
		switch action {
		case "restart":
			return exec.Command("systemctl", "reboot").Start()
		case "shutdown":
			return exec.Command("systemctl", "poweroff").Start()
		case "sleep":
			return exec.Command("systemctl", "suspend").Start()
		case "hibernate":
			return exec.Command("systemctl", "hibernate").Start()
		default:
			return fmt.Errorf("unsupported power action: %s", action)
		}
	default:
		return fmt.Errorf("power actions unsupported on this platform")
	}
}
