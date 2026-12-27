//go:build windows

package activity

import (
	"context"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

func currentWifiSSID() string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "netsh", "wlan", "show", "interfaces")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "SSID") && !strings.HasPrefix(t, "BSSID") {
			if _, val, ok := strings.Cut(t, ":"); ok {
				return strings.TrimSpace(val)
			}
		}
	}
	return ""
}
