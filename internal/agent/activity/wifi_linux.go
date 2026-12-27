//go:build linux

package activity

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

func currentWifiSSID() string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, "iwgetid", "-r").Output(); err == nil {
		if s := strings.TrimSpace(string(out)); s != "" {
			return s
		}
	}
	if out, err := exec.CommandContext(ctx, "nmcli", "-t", "-f", "active,ssid", "dev", "wifi").Output(); err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			if strings.HasPrefix(line, "yes:") {
				return strings.TrimSpace(strings.TrimPrefix(line, "yes:"))
			}
		}
	}
	return ""
}
