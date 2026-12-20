//go:build darwin

package main

import (
	"os"
	"os/user"
	"strconv"
	"syscall"

	"noduno/internal/protocol"
)

func startSessionManager() {}

func runSessionHelper(string) {}

func collectSessionReport() ([]protocol.UserSessionInfo, *protocol.SessionHelperStatus) {
	consoleUser := ""
	consoleUID := uint32(0)
	state := "active"
	if fi, err := os.Stat("/dev/console"); err == nil {
		if st, ok := fi.Sys().(*syscall.Stat_t); ok {
			consoleUID = st.Uid
			if u, err := user.LookupId(strconv.FormatUint(uint64(st.Uid), 10)); err == nil {
				consoleUser = u.Username
			}
		}
	}
	if consoleUser == "" || consoleUser == "root" {
		state = "login_screen"
		if consoleUser == "" {
			consoleUser = "(Login Window)"
		}
	}
	mode := "user_agent"
	desktopReady := os.Geteuid() != 0
	if os.Geteuid() == 0 {
		mode = "system_daemon"
		desktopReady = false
	}
	return []protocol.UserSessionInfo{{
			SessionID:       consoleUID,
			Username:        consoleUser,
			State:           state,
			Active:          true,
			HelperConnected: desktopReady,
		}}, &protocol.SessionHelperStatus{
			Mode:         mode,
			Connected:    desktopReady,
			Username:     consoleUser,
			DesktopReady: desktopReady,
		}
}
