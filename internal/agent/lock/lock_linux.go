//go:build linux

package lock

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"strings"
	"sync"

	"noduno/pkg/protocol"
)

const linuxLockChain = "NODUNO_NETLOCK"

var (
	linuxLockMu      sync.Mutex
	linuxOverlayCmd  *exec.Cmd
	linuxPrevMonOff  bool
	linuxDisabledIDs []string
)

func RunDarwinOverlay() {}

func resetPlatformLockOnStartup() {
	_ = exec.Command("iptables", "-D", "OUTPUT", "-j", linuxLockChain).Run()
	_ = exec.Command("iptables", "-F", linuxLockChain).Run()
	_ = exec.Command("iptables", "-X", linuxLockChain).Run()
	if out, err := exec.Command("xinput", "list", "--id-only").CombinedOutput(); err == nil {
		for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			id := strings.TrimSpace(line)
			if id != "" && id != "2" && id != "3" {
				_ = exec.Command("xinput", "enable", id).Run()
			}
		}
	}
}

func applyPlatformLock(st protocol.DeviceLockState, allowedAPI []net.IP) error {

	_ = exec.Command("iptables", "-D", "OUTPUT", "-j", linuxLockChain).Run()
	_ = exec.Command("iptables", "-F", linuxLockChain).Run()
	_ = exec.Command("iptables", "-X", linuxLockChain).Run()

	if st.InternetDisabled {
		if os.Geteuid() != 0 {
			return fmt.Errorf("internet lock on Linux requires root privileges")
		}
		if len(allowedAPI) == 0 {
			return fmt.Errorf("refusing to disable internet: unable to resolve Noduno API server IP")
		}
		if out, err := exec.Command("iptables", "-N", linuxLockChain).CombinedOutput(); err != nil {
			return fmt.Errorf("iptables -N failed: %v (%s)", err, strings.TrimSpace(string(out)))
		}
		_ = exec.Command("iptables", "-A", linuxLockChain, "-o", "lo", "-j", "ACCEPT").Run()
		for _, ip := range allowedAPI {
			if ip != nil {
				_ = exec.Command("iptables", "-A", linuxLockChain, "-d", ip.String()+"/32", "-j", "ACCEPT").Run()
			}
		}
		_ = exec.Command("iptables", "-A", linuxLockChain, "-j", "DROP").Run()
		if out, err := exec.Command("iptables", "-I", "OUTPUT", "1", "-j", linuxLockChain).CombinedOutput(); err != nil {
			return fmt.Errorf("iptables attach failed: %v (%s)", err, strings.TrimSpace(string(out)))
		}
	}

	linuxLockMu.Lock()
	defer linuxLockMu.Unlock()

	if st.InputLocked {
		if len(linuxDisabledIDs) == 0 {
			if out, err := exec.Command("xinput", "list", "--id-only").CombinedOutput(); err == nil {
				for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
					id := strings.TrimSpace(line)
					if id != "" && id != "2" && id != "3" {
						if exec.Command("xinput", "disable", id).Run() == nil {
							linuxDisabledIDs = append(linuxDisabledIDs, id)
						}
					}
				}
			}
		}
	} else if len(linuxDisabledIDs) > 0 {
		for _, id := range linuxDisabledIDs {
			_ = exec.Command("xinput", "enable", id).Run()
		}
		linuxDisabledIDs = nil
	}

	if linuxOverlayCmd != nil && linuxOverlayCmd.Process != nil {
		_ = linuxOverlayCmd.Process.Kill()
		_, _ = linuxOverlayCmd.Process.Wait()
		linuxOverlayCmd = nil
	}
	if st.ScreenLocked {
		msg := strings.TrimSpace(st.LockMessage)
		if msg == "" {
			msg = "This workstation has been locked by your administrator."
		}
		if _, err := exec.LookPath("zenity"); err == nil {
			cmd := exec.Command("zenity", "--info", "--title=Screen Locked", "--text=🔒 Screen Locked\n\n"+msg, "--no-wrap")
			_ = cmd.Start()
			linuxOverlayCmd = cmd
		}
	}

	if st.MonitorOff {
		_ = exec.Command("xset", "dpms", "force", "off").Run()
	} else if linuxPrevMonOff {
		_ = exec.Command("xset", "dpms", "force", "on").Run()
	}
	linuxPrevMonOff = st.MonitorOff

	return nil
}
