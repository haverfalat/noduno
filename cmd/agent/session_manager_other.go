//go:build !windows && !linux && !darwin

package main

import (
	"os"
	"os/user"

	"noduno/internal/protocol"
)

func startSessionManager() {}

func runSessionHelper(string) {}

func collectSessionReport() ([]protocol.UserSessionInfo, *protocol.SessionHelperStatus) {
	uname := ""
	if u, err := user.Current(); err == nil {
		uname = u.Username
	}
	mode := "user_agent"
	desktopReady := true
	if os.Geteuid() == 0 {
		mode = "system_daemon"
		desktopReady = false
	}
	return []protocol.UserSessionInfo{{
			SessionID:       uint32(os.Getuid()),
			Username:        uname,
			State:           "active",
			Active:          true,
			HelperConnected: desktopReady,
		}}, &protocol.SessionHelperStatus{
			Mode:         mode,
			Connected:    desktopReady,
			Username:     uname,
			DesktopReady: desktopReady,
		}
}
