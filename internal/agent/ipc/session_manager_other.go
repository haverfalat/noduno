//go:build !windows && !linux && !darwin

package ipc

import (
	"os"
	"os/user"

	"noduno/pkg/protocol"
)

func StartSessionManager() {}

func runSessionHelper(string) {}

func CollectSessionReport() ([]protocol.UserSessionInfo, *protocol.SessionHelperStatus) {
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
