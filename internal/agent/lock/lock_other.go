//go:build (!windows && !darwin && !linux) || (darwin && !cgo)

package lock

import (
	"fmt"
	"net"

	"noduno/pkg/protocol"
)

func RunDarwinOverlay()           {}
func resetPlatformLockOnStartup() {}

func applyPlatformLock(st protocol.DeviceLockState, allowedAPI []net.IP) error {
	if !st.InternetDisabled && !st.ScreenLocked && !st.InputLocked && !st.MonitorOff {
		return nil
	}
	return fmt.Errorf("device restrictions are not supported on this platform")
}
