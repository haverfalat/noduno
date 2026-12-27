//go:build linux

package activity

import (
	"context"
	"os/exec"
	"strings"
	"sync"
	"time"
)

var (
	wifiToolsOnce sync.Once
	linuxIwgetid  string
	linuxNmcli    string
)

func initWifiTools() {
	wifiToolsOnce.Do(func() {
		linuxIwgetid, _ = exec.LookPath("iwgetid")
		linuxNmcli, _ = exec.LookPath("nmcli")
	})
}

func currentWifiSSID() string {
	initWifiTools()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if linuxIwgetid != "" {
		if out, err := exec.CommandContext(ctx, linuxIwgetid, "-r").Output(); err == nil {
			if s := strings.TrimSpace(string(out)); s != "" {
				return s
			}
		}
	}
	if linuxNmcli != "" {
		// Query active connections instead of `dev wifi` to avoid triggering Wi-Fi scans.
		if out, err := exec.CommandContext(ctx, linuxNmcli, "-t", "-f", "TYPE,NAME", "connection", "show", "--active").Output(); err == nil {
			for _, line := range strings.Split(string(out), "\n") {
				if strings.HasPrefix(line, "802-11-wireless:") {
					return strings.TrimSpace(strings.TrimPrefix(line, "802-11-wireless:"))
				}
			}
		}
	}
	return ""
}
