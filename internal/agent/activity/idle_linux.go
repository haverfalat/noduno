//go:build linux

package activity

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"noduno/internal/agent/ipc"
)

var (
	idleToolsOnce   sync.Once
	linuxXprintidle string
	linuxGdbus      string
	linuxLoginctl   string
)

func initIdleTools() {
	idleToolsOnce.Do(func() {
		linuxXprintidle, _ = exec.LookPath("xprintidle")
		linuxGdbus, _ = exec.LookPath("gdbus")
		linuxLoginctl, _ = exec.LookPath("loginctl")
	})
}

func idleDuration() time.Duration {
	initIdleTools()
	if linuxXprintidle != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		out, err := ipc.LinuxUserCommand(ctx, linuxXprintidle).Output()
		cancel()
		if err == nil {
			if ms, err := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64); err == nil && ms >= 0 {
				return time.Duration(ms) * time.Millisecond
			}
		}
	}

	if linuxGdbus != "" {
		// GNOME / Mutter Wayland
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		out, err := ipc.LinuxUserCommand(ctx, linuxGdbus, "call", "--session",
			"--dest", "org.gnome.Mutter.IdleMonitor",
			"--object-path", "/org/gnome/Mutter/IdleMonitor/Core",
			"--method", "org.gnome.Mutter.IdleMonitor.GetIdletime").Output()
		cancel()
		if err == nil {
			if ms, ok := parseDBusUint(string(out)); ok {
				return time.Duration(ms) * time.Millisecond
			}
		}

		// KDE / freedesktop ScreenSaver
		ctx2, cancel2 := context.WithTimeout(context.Background(), 2*time.Second)
		out2, err2 := ipc.LinuxUserCommand(ctx2, linuxGdbus, "call", "--session",
			"--dest", "org.freedesktop.ScreenSaver",
			"--object-path", "/org/freedesktop/ScreenSaver",
			"--method", "org.freedesktop.ScreenSaver.GetSessionIdleTime").Output()
		cancel2()
		if err2 == nil {
			if ms, ok := parseDBusUint(string(out2)); ok {
				return time.Duration(ms) * time.Millisecond
			}
		}
	}

	// Universal systemd-logind fallback (Hyprland, Sway, TTY, etc.)
	if linuxLoginctl != "" {
		if sess, ok := ipc.ActiveLinuxGUISession(); ok && sess.ID != "" {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			out, err := exec.CommandContext(ctx, linuxLoginctl, "show-session", sess.ID,
				"-p", "IdleHint", "-p", "IdleSinceHint", "--value").Output()
			cancel()
			if err == nil {
				lines := strings.Split(strings.TrimSpace(string(out)), "\n")
				if len(lines) >= 2 && strings.EqualFold(strings.TrimSpace(lines[0]), "yes") {
					if usec, err := strconv.ParseInt(strings.TrimSpace(lines[1]), 10, 64); err == nil && usec > 0 {
						since := time.UnixMicro(usec)
						if d := time.Since(since); d > 0 {
							return d
						}
					}
				}
			}
		}
	}

	return 0
}

// parseDBusUint extracts the first unsigned integer from gdbus output like "(uint64 12345,)".
func parseDBusUint(s string) (int64, bool) {
	s = strings.TrimSpace(s)
	for _, f := range strings.Fields(strings.NewReplacer("(", " ", ")", " ", ",", " ").Replace(s)) {
		if v, err := strconv.ParseInt(f, 10, 64); err == nil && v >= 0 {
			return v, true
		}
	}
	return 0, false
}
