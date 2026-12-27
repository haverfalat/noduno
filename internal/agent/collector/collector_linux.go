//go:build linux

package collector

import (
	"context"
	"encoding/json"
	"os/exec"
	"strings"
	"time"

	"noduno/internal/agent/ipc"
)

func GetActiveWindowTitle() (appName, title string) {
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
	if _, err := exec.LookPath("xdotool"); err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		out, err := ipc.LinuxUserCommand(ctx, "xdotool", "getactivewindow", "getwindowname").Output()
		cancel()
		if err == nil {
			return "x11", strings.TrimSpace(string(out))
		}
	}
	return "", ""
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
