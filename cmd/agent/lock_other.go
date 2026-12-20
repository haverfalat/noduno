//go:build !windows && !darwin && !linux

package main

import (
	"fmt"
	"net"

	"noduno/internal/protocol"
)

func runDarwinLockOverlay() {}

func applyPlatformLock(st protocol.DeviceLockState, allowedAPI []net.IP) error {
	if !st.InternetDisabled && !st.ScreenLocked && !st.InputLocked && !st.MonitorOff {
		return nil
	}
	return fmt.Errorf("device restrictions are not supported on this platform")
}
