//go:build darwin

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
	if out, err := exec.CommandContext(ctx, "ipconfig", "getsummary", "en0").Output(); err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			t := strings.TrimSpace(line)
			if strings.HasPrefix(t, "SSID") && !strings.HasPrefix(t, "BSSID") {
				if _, val, ok := strings.Cut(t, ":"); ok {
					s := strings.TrimSpace(val)
					if s != "" && s != "<redacted>" {
						return s
					}
				}
			}
		}
	}
	if out, err := exec.CommandContext(ctx, "networksetup", "-getairportnetwork", "en0").Output(); err == nil {
		s := strings.TrimSpace(string(out))
		if _, val, ok := strings.Cut(s, ":"); ok {
			return strings.TrimSpace(val)
		}
	}
	return ""
}
