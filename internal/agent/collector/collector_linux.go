//go:build linux

package collector

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"noduno/internal/agent/ipc"
)

var (
	linuxWinToolsOnce sync.Once
	linuxHyprctl      string
	linuxSwaymsg      string
	linuxKdotool      string
	linuxXdotool      string
	linuxWmctrl       string

	linuxWinMu       sync.Mutex
	linuxWinApp      string
	linuxWinTitle    string
	linuxWinCachedAt time.Time
)

func initLinuxWinTools() {
	linuxWinToolsOnce.Do(func() {
		linuxHyprctl, _ = exec.LookPath("hyprctl")
		linuxSwaymsg, _ = exec.LookPath("swaymsg")
		linuxKdotool, _ = exec.LookPath("kdotool")
		linuxXdotool, _ = exec.LookPath("xdotool")
		linuxWmctrl, _ = exec.LookPath("wmctrl")
	})
}

func GetActiveWindowTitle() (appName, title string) {
	linuxWinMu.Lock()
	if time.Since(linuxWinCachedAt) < 1500*time.Millisecond {
		a, t := linuxWinApp, linuxWinTitle
		linuxWinMu.Unlock()
		return a, t
	}
	linuxWinMu.Unlock()

	appName, title = queryLinuxActiveWindow()
	linuxWinMu.Lock()
	linuxWinApp, linuxWinTitle, linuxWinCachedAt = appName, title, time.Now()
	linuxWinMu.Unlock()
	return appName, title
}

func queryLinuxActiveWindow() (appName, title string) {
	initLinuxWinTools()

	// Hyprland
	if linuxHyprctl != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		out, err := ipc.LinuxUserCommand(ctx, linuxHyprctl, "activewindow", "-j").Output()
		cancel()
		if err == nil && len(out) > 0 {
			var w struct {
				Class string `json:"class"`
				Title string `json:"title"`
			}
			if json.Unmarshal(out, &w) == nil && (w.Class != "" || w.Title != "") {
				return strings.TrimSpace(w.Class), strings.TrimSpace(w.Title)
			}
		}
	}

	// Sway
	if linuxSwaymsg != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		out, err := ipc.LinuxUserCommand(ctx, linuxSwaymsg, "-t", "get_tree").Output()
		cancel()
		if err == nil && len(out) > 0 {
			if app, ttl := parseSwayFocused(out); app != "" || ttl != "" {
				return app, ttl
			}
		}
	}

	// KDE Plasma / KWin Wayland
	if linuxKdotool != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		widOut, err := ipc.LinuxUserCommand(ctx, linuxKdotool, "getactivewindow").Output()
		cancel()
		if err == nil {
			wid := strings.TrimSpace(string(widOut))
			if wid != "" {
				ctx2, cancel2 := context.WithTimeout(context.Background(), 2*time.Second)
				clsOut, _ := ipc.LinuxUserCommand(ctx2, linuxKdotool, "getwindowclassname", wid).Output()
				ttlOut, _ := ipc.LinuxUserCommand(ctx2, linuxKdotool, "getwindowname", wid).Output()
				cancel2()
				cls := strings.TrimSpace(string(clsOut))
				ttl := strings.TrimSpace(string(ttlOut))
				if cls != "" || ttl != "" {
					return cls, ttl
				}
			}
		}
	}

	// X11 (xdotool) with real process name via /proc/<pid>/comm
	if linuxXdotool != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		widOut, err := ipc.LinuxUserCommand(ctx, linuxXdotool, "getactivewindow").Output()
		cancel()
		if err == nil {
			wid := strings.TrimSpace(string(widOut))
			if wid != "" {
				ctx2, cancel2 := context.WithTimeout(context.Background(), 2*time.Second)
				ttlOut, _ := ipc.LinuxUserCommand(ctx2, linuxXdotool, "getwindowname", wid).Output()
				pidOut, _ := ipc.LinuxUserCommand(ctx2, linuxXdotool, "getwindowpid", wid).Output()
				cancel2()
				ttl := strings.TrimSpace(string(ttlOut))
				app := ""
				if pid := strings.TrimSpace(string(pidOut)); pid != "" {
					if comm, err := os.ReadFile(filepath.Join("/proc", pid, "comm")); err == nil {
						app = strings.TrimSpace(string(comm))
					}
				}
				if app == "" && ttl != "" {
					app = "x11"
				}
				if app != "" || ttl != "" {
					return app, ttl
				}
			}
		}
	}
	return "", ""
}

type swayNode struct {
	Name          string     `json:"name"`
	AppID         string     `json:"app_id"`
	Focused       bool       `json:"focused"`
	Nodes         []swayNode `json:"nodes"`
	FloatingNodes []swayNode `json:"floating_nodes"`
	WindowProps   struct {
		Class string `json:"class"`
	} `json:"window_properties"`
}

func parseSwayFocused(raw []byte) (string, string) {
	var root swayNode
	if json.Unmarshal(raw, &root) != nil {
		return "", ""
	}
	var walk func(n *swayNode) (string, string, bool)
	walk = func(n *swayNode) (string, string, bool) {
		if n.Focused {
			app := strings.TrimSpace(n.AppID)
			if app == "" {
				app = strings.TrimSpace(n.WindowProps.Class)
			}
			return app, strings.TrimSpace(n.Name), true
		}
		for i := range n.Nodes {
			if a, t, ok := walk(&n.Nodes[i]); ok {
				return a, t, true
			}
		}
		for i := range n.FloatingNodes {
			if a, t, ok := walk(&n.FloatingNodes[i]); ok {
				return a, t, true
			}
		}
		return "", "", false
	}
	a, t, _ := walk(&root)
	return a, t
}

func SnapshotOpenWindows() map[string]string {
	initLinuxWinTools()
	if linuxWmctrl != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		out, err := ipc.LinuxUserCommand(ctx, linuxWmctrl, "-l").Output()
		cancel()
		if err == nil {
			res := map[string]string{}
			for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
				fields := strings.Fields(line)
				if len(fields) >= 4 {
					res[fields[0]] = strings.Join(fields[3:], " ")
				}
			}
			return res
		}
	}
	return nil
}
