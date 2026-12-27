package activity

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"noduno/internal/agent/sysmgmt"
	"noduno/pkg/core/events"
)

var (
	fwToolsOnce sync.Once
	fwUfw       string
	fwCmd       string
)

func initFwTools() {
	fwToolsOnce.Do(func() {
		fwUfw, _ = exec.LookPath("ufw")
		fwCmd, _ = exec.LookPath("firewall-cmd")
	})
}

type securityMonitor struct {
	lastServices map[string]string
	lastFiles    map[string]string
	lastUsers    map[string]bool
	lastStartup  map[string]string
	lastFirewall string
	initDone     bool
}

func newSecurityMonitor() *securityMonitor {
	return &securityMonitor{
		lastServices: snapshotServices(),
		lastFiles:    snapshotCriticalFiles(),
		lastUsers:    snapshotLocalUsers(),
		lastStartup:  snapshotStartupItems(),
		lastFirewall: snapshotFirewallState(),
		initDone:     true,
	}
}

func (m *securityMonitor) tickSecurity(emit eventEmitFn) {
	curSvcs := snapshotServices()
	for name, st := range curSvcs {
		if prev, ok := m.lastServices[name]; ok && prev != st {
			sev := events.SevInfo
			if st == "failed" {
				sev = events.SevWarn
			}
			emit("security.service."+st, name, sev, map[string]any{
				"service": name, "prev_status": prev, "status": st,
			})
		}
	}
	m.lastServices = curSvcs

	// Critical file integrity watch (hosts, sshd_config, sudoers, authorized_keys)
	curFiles := snapshotCriticalFiles()
	for path, hash := range curFiles {
		if prev, existed := m.lastFiles[path]; !existed {
			emit("security.file.created", path, events.SevWarn, map[string]any{"path": path, "sha256_short": hash})
		} else if prev != hash {
			emit("security.file.modified", path, events.SevWarn, map[string]any{"path": path, "old_hash": prev, "new_hash": hash})
		}
	}
	for path := range m.lastFiles {
		if _, exists := curFiles[path]; !exists {
			emit("security.file.removed", path, events.SevWarn, map[string]any{"path": path})
		}
	}
	m.lastFiles = curFiles

	// Firewall state change
	curFW := snapshotFirewallState()
	if curFW != "" && m.lastFirewall != "" && curFW != m.lastFirewall {
		sev := events.SevInfo
		if strings.Contains(strings.ToLower(curFW), "off") || strings.Contains(strings.ToLower(curFW), "inactive") || strings.Contains(strings.ToLower(curFW), "disabled") {
			sev = events.SevWarn
		}
		emit("security.firewall.changed", curFW, sev, map[string]any{"old_state": m.lastFirewall, "new_state": curFW})
	}
	if curFW != "" {
		m.lastFirewall = curFW
	}
}

func (m *securityMonitor) tickVerySlow(emit eventEmitFn) {
	// Local user accounts added/removed
	curUsers := snapshotLocalUsers()
	if len(curUsers) > 0 {
		for u := range curUsers {
			if !m.lastUsers[u] {
				emit("security.user.created", u, events.SevWarn, map[string]any{"username": u})
			}
		}
		for u := range m.lastUsers {
			if !curUsers[u] {
				emit("security.user.removed", u, events.SevWarn, map[string]any{"username": u})
			}
		}
		m.lastUsers = curUsers
	}

	// Startup / persistence items added/removed
	curStartup := snapshotStartupItems()
	if len(curStartup) > 0 || len(m.lastStartup) > 0 {
		for k, val := range curStartup {
			if prev, existed := m.lastStartup[k]; !existed {
				emit("security.startup.added", k, events.SevWarn, map[string]any{"item": k, "value": val})
			} else if prev != val {
				emit("security.startup.modified", k, events.SevWarn, map[string]any{"item": k, "old_value": prev, "new_value": val})
			}
		}
		for k, val := range m.lastStartup {
			if _, exists := curStartup[k]; !exists {
				emit("security.startup.removed", k, events.SevInfo, map[string]any{"item": k, "value": val})
			}
		}
		m.lastStartup = curStartup
	}
}

func snapshotServices() map[string]string {
	out := map[string]string{}
	list, err := sysmgmt.ListServices()
	if err != nil {
		return out
	}
	for _, s := range list {
		out[s.Name] = s.Status
	}
	return out
}

func hashFileShort(path string) (string, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8]), true
}

func snapshotCriticalFiles() map[string]string {
	out := map[string]string{}
	var paths []string
	switch runtime.GOOS {
	case "windows":
		sysRoot := os.Getenv("SystemRoot")
		if sysRoot == "" {
			sysRoot = `C:\Windows`
		}
		paths = append(paths, filepath.Join(sysRoot, "System32", "drivers", "etc", "hosts"))
		if matches, _ := filepath.Glob(`C:\Users\*\.ssh\authorized_keys`); len(matches) > 0 {
			paths = append(paths, matches...)
		}
		paths = append(paths, `C:\ProgramData\ssh\administrators_authorized_keys`, `C:\ProgramData\ssh\sshd_config`)
	case "linux":
		paths = append(paths, "/etc/hosts", "/etc/ssh/sshd_config", "/etc/sudoers", "/root/.ssh/authorized_keys",
			"/etc/ssl/certs/ca-certificates.crt", "/etc/pki/tls/certs/ca-bundle.crt")
		if matches, _ := filepath.Glob("/home/*/.ssh/authorized_keys"); len(matches) > 0 {
			paths = append(paths, matches...)
		}
	case "darwin":
		paths = append(paths, "/etc/hosts", "/etc/ssh/sshd_config", "/etc/sudoers",
			"/Library/Keychains/System.keychain")
		if matches, _ := filepath.Glob("/Users/*/.ssh/authorized_keys"); len(matches) > 0 {
			paths = append(paths, matches...)
		}
	}
	for _, p := range paths {
		if h, ok := hashFileShort(p); ok {
			out[p] = h
		}
	}
	return out
}

func snapshotLocalUsers() map[string]bool {
	out := map[string]bool{}
	switch runtime.GOOS {
	case "linux":
		if b, err := os.ReadFile("/etc/passwd"); err == nil {
			for _, line := range strings.Split(string(b), "\n") {
				if i := strings.IndexByte(line, ':'); i > 0 {
					out[line[:i]] = true
				}
			}
		}
	case "darwin":
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if b, err := exec.CommandContext(ctx, "dscl", ".", "list", "/Users").Output(); err == nil {
			for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
				u := strings.TrimSpace(line)
				if u != "" && !strings.HasPrefix(u, "_") {
					out[u] = true
				}
			}
		}
	case "windows":
		if k, err := sysmgmt.ListRegistryKey(`HKLM\SOFTWARE\Microsoft\Windows NT\CurrentVersion\ProfileList`); err == nil && k != nil {
			for _, sub := range k.Subkeys {
				if sk, err := sysmgmt.ListRegistryKey(`HKLM\SOFTWARE\Microsoft\Windows NT\CurrentVersion\ProfileList\` + sub); err == nil && sk != nil {
					for _, v := range sk.Values {
						if strings.EqualFold(v.Name, "ProfileImagePath") && v.Data != "" {
							out[filepath.Base(v.Data)] = true
						}
					}
				}
			}
		}
	}
	return out
}

func snapshotStartupItems() map[string]string {
	out := map[string]string{}
	switch runtime.GOOS {
	case "windows":
		for _, root := range []string{
			`HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\Run`,
			`HKLM\SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Run`,
			`HKCU\SOFTWARE\Microsoft\Windows\CurrentVersion\Run`,
		} {
			if k, err := sysmgmt.ListRegistryKey(root); err == nil && k != nil {
				for _, v := range k.Values {
					out[root+`\`+v.Name] = v.Data
				}
			}
		}
		if k, err := sysmgmt.ListRegistryKey(`HKLM\SOFTWARE\Microsoft\SystemCertificates\ROOT\Certificates`); err == nil && k != nil {
			for _, sub := range k.Subkeys {
				out["root_ca:"+sub] = "trusted"
			}
		}
		if matches, _ := filepath.Glob(`C:\Windows\System32\Tasks\*`); len(matches) > 0 {
			for _, m := range matches {
				if st, err := os.Stat(m); err == nil && !st.IsDir() {
					out["task:"+filepath.Base(m)] = st.ModTime().UTC().Format(time.RFC3339)
				}
			}
		}
	case "linux":
		for _, pat := range []string{
			"/etc/crontab",
			"/etc/cron.d/*",
			"/var/spool/cron/crontabs/*",
			"/etc/systemd/system/*.timer",
			"/etc/systemd/system/*.service",
			"/etc/xdg/autostart/*.desktop",
			"/home/*/.config/autostart/*.desktop",
		} {
			if matches, _ := filepath.Glob(pat); len(matches) > 0 {
				for _, m := range matches {
					if h, ok := hashFileShort(m); ok {
						out[m] = h
					}
				}
			}
		}
	case "darwin":
		for _, pat := range []string{
			"/Library/LaunchDaemons/*.plist",
			"/Library/LaunchAgents/*.plist",
			"/Users/*/Library/LaunchAgents/*.plist",
		} {
			if matches, _ := filepath.Glob(pat); len(matches) > 0 {
				for _, m := range matches {
					if h, ok := hashFileShort(m); ok {
						out[m] = h
					}
				}
			}
		}
	}
	return out
}

func snapshotFirewallState() string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	switch runtime.GOOS {
	case "windows":
		out, err := exec.CommandContext(ctx, "netsh", "advfirewall", "show", "allprofiles", "state").Output()
		if err != nil {
			return ""
		}
		var states []string
		for _, line := range strings.Split(string(out), "\n") {
			low := strings.ToLower(strings.TrimSpace(line))
			if strings.HasPrefix(low, "state") {
				states = append(states, strings.Join(strings.Fields(low), " "))
			}
		}
		return strings.Join(states, "; ")
	case "linux":
		initFwTools()
		if fwUfw != "" {
			if out, err := exec.CommandContext(ctx, fwUfw, "status").Output(); err == nil {
				first := strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
				if first != "" {
					return first
				}
			}
		}
		if fwCmd != "" {
			if out, err := exec.CommandContext(ctx, fwCmd, "--state").Output(); err == nil {
				return "firewalld: " + strings.TrimSpace(string(out))
			}
		}
	case "darwin":
		if out, err := exec.CommandContext(ctx, "/usr/libexec/ApplicationFirewall/socketfilterfw", "--getglobalstate").Output(); err == nil {
			return strings.TrimSpace(string(out))
		}
	}
	return ""
}
