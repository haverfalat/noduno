//go:build linux

package collector

import (
	"os/exec"
	"strings"
)

func GetActiveWindowTitle() (appName, title string) {
	if _, err := exec.LookPath("xdotool"); err == nil {
		out, err := exec.Command("xdotool", "getactivewindow", "getwindowname").Output()
		if err == nil {
			return "x11", strings.TrimSpace(string(out))
		}
	}
	return "", ""
}

func SnapshotOpenWindows() map[string]string {
	if _, err := exec.LookPath("wmctrl"); err == nil {
		out, err := exec.Command("wmctrl", "-l").Output()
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
