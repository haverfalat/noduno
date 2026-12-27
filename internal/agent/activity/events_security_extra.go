package activity

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"noduno/pkg/core/events"
)

var (
	journalctlOnce sync.Once
	journalctlPath string
)

func getJournalctl() string {
	journalctlOnce.Do(func() {
		journalctlPath, _ = exec.LookPath("journalctl")
	})
	return journalctlPath
}

type securityExtraMonitor struct {
	seenLogLines map[string]time.Time
	lastCrashes  map[string]bool
}

func newSecurityExtraMonitor() *securityExtraMonitor {
	return &securityExtraMonitor{
		seenLogLines: map[string]time.Time{},
		lastCrashes:  snapshotMacCrashReports(),
	}
}

func (m *securityExtraMonitor) tickAuthAndCrashes(emit eventEmitFn, logSecurity, logSystem bool) {
	now := time.Now()
	if len(m.seenLogLines) > 512 {
		cutoff := now.Add(-10 * time.Minute)
		for k, t := range m.seenLogLines {
			if t.Before(cutoff) {
				delete(m.seenLogLines, k)
			}
		}
	}
	once := func(key string) bool {
		if _, exists := m.seenLogLines[key]; exists {
			return false
		}
		m.seenLogLines[key] = now
		return true
	}

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()

	switch runtime.GOOS {
	case "linux":
		if jc := getJournalctl(); jc != "" {
			if logSecurity {
				out, err := exec.CommandContext(ctx, jc, "--since", "35 seconds ago", "--no-pager", "-n", "40", "-o", "short-iso").Output()
				if err == nil {
					for _, line := range strings.Split(string(out), "\n") {
						line = strings.TrimSpace(line)
						if line == "" {
							continue
						}
						low := strings.ToLower(line)
						if strings.Contains(low, "failed password") || strings.Contains(low, "authentication failure") || strings.Contains(low, "invalid user") {
							if once("auth:" + line) {
								emit("security.auth.failed", truncateStr(line, 180), events.SevWarn, map[string]any{"log": truncateStr(line, 400)})
							}
						} else if strings.Contains(low, "sudo:") && strings.Contains(low, "command=") {
							if once("sudo:" + line) {
								emit("security.privilege.sudo", truncateStr(line, 180), events.SevInfo, map[string]any{"log": truncateStr(line, 400)})
							}
						}
					}
				}
			}
			if logSystem {
				out, err := exec.CommandContext(ctx, jc, "-k", "--since", "35 seconds ago", "--no-pager", "-n", "30", "-o", "short-iso").Output()
				if err == nil {
					for _, line := range strings.Split(string(out), "\n") {
						line = strings.TrimSpace(line)
						if line == "" {
							continue
						}
						low := strings.ToLower(line)
						if strings.Contains(low, "out of memory: killed process") || strings.Contains(low, "oom-kill") {
							if once("oom:" + line) {
								emit("system.crash.oom", truncateStr(line, 180), events.SevWarn, map[string]any{"log": truncateStr(line, 400)})
							}
						} else if strings.Contains(low, "segfault at") {
							if once("segfault:" + line) {
								emit("system.crash.segfault", truncateStr(line, 180), events.SevWarn, map[string]any{"log": truncateStr(line, 400)})
							}
						}
					}
				}
			}
		}

	case "windows":
		if logSecurity {
			q := `*[System[(EventID=4625) and TimeCreated[timediff(@SystemTime) <= 35000]]]`
			if out, err := exec.CommandContext(ctx, "wevtutil", "qe", "Security", "/q:"+q, "/c:5", "/f:text").Output(); err == nil && len(out) > 0 {
				for _, block := range strings.Split(string(out), "Event[") {
					block = strings.TrimSpace(block)
					if block == "" {
						continue
					}
					key := "win4625:" + truncateStr(block, 120)
					if once(key) {
						emit("security.auth.failed", "Windows failed logon (Event 4625)", events.SevWarn, map[string]any{
							"event_id": 4625, "detail": truncateStr(block, 400),
						})
					}
				}
			}
		}
		if logSystem {
			q := `*[System[(EventID=41 or EventID=6008 or EventID=1001) and TimeCreated[timediff(@SystemTime) <= 45000]]]`
			if out, err := exec.CommandContext(ctx, "wevtutil", "qe", "System", "/q:"+q, "/c:5", "/f:text").Output(); err == nil && len(out) > 0 {
				for _, block := range strings.Split(string(out), "Event[") {
					block = strings.TrimSpace(block)
					if block == "" {
						continue
					}
					key := "wincrash:" + truncateStr(block, 120)
					if once(key) {
						emit("system.crash.bsod", "Windows unexpected shutdown / BugCheck", events.SevWarn, map[string]any{
							"detail": truncateStr(block, 400),
						})
					}
				}
			}
		}

	case "darwin":
		if logSecurity {
			out, err := exec.CommandContext(ctx, "log", "show", "--last", "35s", "--style", "compact",
				"--predicate", `eventMessage CONTAINS "Failed to authenticate" OR process == "sudo"`).Output()
			if err == nil {
				for _, line := range strings.Split(string(out), "\n")[1:] {
					line = strings.TrimSpace(line)
					if line == "" {
						continue
					}
					if strings.Contains(line, "Failed to authenticate") && once("macauth:"+line) {
						emit("security.auth.failed", truncateStr(line, 180), events.SevWarn, map[string]any{"log": truncateStr(line, 400)})
					} else if strings.Contains(line, "sudo") && strings.Contains(line, "COMMAND=") && once("macsudo:"+line) {
						emit("security.privilege.sudo", truncateStr(line, 180), events.SevInfo, map[string]any{"log": truncateStr(line, 400)})
					}
				}
			}
		}
		if logSystem {
			cur := snapshotMacCrashReports()
			for name := range cur {
				if !m.lastCrashes[name] {
					emit("system.crash.report", name, events.SevWarn, map[string]any{"report": name})
				}
			}
			m.lastCrashes = cur
		}
	}
}

func snapshotMacCrashReports() map[string]bool {
	out := map[string]bool{}
	if runtime.GOOS != "darwin" {
		return out
	}
	for _, pat := range []string{"/Library/Logs/DiagnosticReports/*.ips", "/Library/Logs/DiagnosticReports/*.crash"} {
		if matches, _ := filepath.Glob(pat); len(matches) > 0 {
			for _, m := range matches {
				out[filepath.Base(m)] = true
			}
		}
	}
	return out
}

func truncateStr(s string, maxLen int) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) > maxLen {
		return s[:maxLen] + "..."
	}
	return s
}

func isExecutablePath(p string) bool {
	ext := strings.ToLower(filepath.Ext(p))
	switch ext {
	case ".exe", ".msi", ".dll", ".ps1", ".bat", ".cmd", ".vbs", ".sh", ".deb", ".rpm", ".dmg", ".pkg", ".appimage":
		return true
	}
	return false
}

func isRemovablePath(p string) bool {
	clean := filepath.Clean(p)
	switch runtime.GOOS {
	case "linux":
		return strings.HasPrefix(clean, "/mnt/") || strings.HasPrefix(clean, "/media/") || strings.HasPrefix(clean, "/run/media/")
	case "darwin":
		return strings.HasPrefix(clean, "/Volumes/")
	case "windows":
		return len(clean) >= 2 && clean[1] == ':' && !strings.EqualFold(clean[:1], "C")
	}
	return false
}

func fileSizeAndHash(p string) (int64, string) {
	st, err := os.Stat(p)
	if err != nil || st.IsDir() {
		return 0, ""
	}
	size := st.Size()
	if size <= 0 || size > 50<<20 {
		return size, ""
	}
	if h, ok := hashFileShort(p); ok {
		return size, h
	}
	return size, ""
}
