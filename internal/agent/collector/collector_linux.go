//go:build linux

package collector

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"noduno/internal/agent/ipc"
)

func GetActiveWindowTitle() (appName, title string) {
	// Hyprland
	if _, err := exec.LookPath("hyprctl"); err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		out, err := ipc.LinuxUserCommand(ctx, "hyprctl", "activewindow", "-j").Output()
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
	if _, err := exec.LookPath("swaymsg"); err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		out, err := ipc.LinuxUserCommand(ctx, "swaymsg", "-t", "get_tree").Output()
		cancel()
		if err == nil && len(out) > 0 {
			if app, ttl := parseSwayFocused(out); app != "" || ttl != "" {
				return app, ttl
			}
		}
	}

	// KDE Plasma / KWin Wayland
	if _, err := exec.LookPath("kdotool"); err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		widOut, err := ipc.LinuxUserCommand(ctx, "kdotool", "getactivewindow").Output()
		cancel()
		if err == nil {
			wid := strings.TrimSpace(string(widOut))
			if wid != "" {
				ctx2, cancel2 := context.WithTimeout(context.Background(), 2*time.Second)
				clsOut, _ := ipc.LinuxUserCommand(ctx2, "kdotool", "getwindowclassname", wid).Output()
				ttlOut, _ := ipc.LinuxUserCommand(ctx2, "kdotool", "getwindowname", wid).Output()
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
	if _, err := exec.LookPath("xdotool"); err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		widOut, err := ipc.LinuxUserCommand(ctx, "xdotool", "getactivewindow").Output()
		cancel()
		if err == nil {
			wid := strings.TrimSpace(string(widOut))
			if wid != "" {
				ctx2, cancel2 := context.WithTimeout(context.Background(), 2*time.Second)
				ttlOut, _ := ipc.LinuxUserCommand(ctx2, "xdotool", "getwindowname", wid).Output()
				pidOut, _ := ipc.LinuxUserCommand(ctx2, "xdotool", "getwindowpid", wid).Output()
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
	if _, err := exec.LookPath("wmctrl"); err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		out, err := ipc.LinuxUserCommand(ctx, "wmctrl", "-l").Output()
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
