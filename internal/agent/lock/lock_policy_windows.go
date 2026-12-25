//go:build windows

package lock

import (
	"fmt"
	"net"
	"os/exec"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows/registry"

	"noduno/internal/agent/ipc"
	"noduno/pkg/protocol"
)

const (
	winFirewallAllowV4 = "NodunoAllowAPIv4"
	winFirewallRuleV4  = "NodunoBlockInternet"
	winFirewallRuleV6  = "NodunoBlockInternet6"
)

func resetPlatformLockOnStartup() {
	_ = exec.Command("netsh", "advfirewall", "firewall", "delete", "rule", "name="+winFirewallAllowV4).Run()
	_ = exec.Command("netsh", "advfirewall", "firewall", "delete", "rule", "name="+winFirewallRuleV4).Run()
	_ = exec.Command("netsh", "advfirewall", "firewall", "delete", "rule", "name="+winFirewallRuleV6).Run()
	restoreWindowsRoutes(nil)
	SetWindowsPolicies(false, false)
}

func applyPlatformLock(st protocol.DeviceLockState, allowedAPI []net.IP) error {
	_ = exec.Command("netsh", "advfirewall", "firewall", "delete", "rule", "name="+winFirewallAllowV4).Run()
	_ = exec.Command("netsh", "advfirewall", "firewall", "delete", "rule", "name="+winFirewallRuleV4).Run()
	_ = exec.Command("netsh", "advfirewall", "firewall", "delete", "rule", "name="+winFirewallRuleV6).Run()

	if st.InternetDisabled {
		if len(allowedAPI) == 0 {
			return fmt.Errorf("refusing to disable internet: unable to resolve Noduno API server IP")
		}
		_ = lockWindowsRoutes(allowedAPI)
		_ = exec.Command("netsh", "advfirewall", "set", "allprofiles", "state", "on").Run()

		var allowIPs []string
		for _, ip := range allowedAPI {
			if ip != nil {
				allowIPs = append(allowIPs, ip.String()+"/32")
			}
		}
		if len(allowIPs) > 0 {
			_ = exec.Command(
				"netsh", "advfirewall", "firewall", "add", "rule",
				"name="+winFirewallAllowV4,
				"dir=out", "action=allow", "profile=any", "enable=yes",
				"remoteip="+strings.Join(allowIPs, ","),
			).Run()
		}

		cidrs := computeComplementIPv4CIDRs(allowedAPI)
		if out, err := exec.Command(
			"netsh", "advfirewall", "firewall", "add", "rule",
			"name="+winFirewallRuleV4,
			"dir=out", "action=block", "profile=any", "enable=yes",
			"remoteip="+strings.Join(cidrs, ","),
		).CombinedOutput(); err != nil {
			return fmt.Errorf("netsh IPv4 block failed: %v (%s)", err, strings.TrimSpace(string(out)))
		}
		_ = exec.Command(
			"netsh", "advfirewall", "firewall", "add", "rule",
			"name="+winFirewallRuleV6,
			"dir=out", "action=block", "profile=any", "enable=yes",
			"remoteip=2000::/3",
		).Run()
	} else {
		restoreWindowsRoutes(allowedAPI)
	}

	SetWindowsPolicies(st.ScreenLocked || st.InputLocked || st.MonitorOff, st.InternetDisabled)

	resp, err := ipc.Call(ipc.Request{
		Op:   "lock.apply",
		Lock: &st,
	}, 10*time.Second)
	if err != nil {
		if !st.ScreenLocked && !st.InputLocked && !st.MonitorOff {
			return nil
		}
		return err
	}
	if !resp.OK && resp.Error != "" {
		return fmt.Errorf("%s", resp.Error)
	}
	return nil
}

func setRegDWORD(root registry.Key, path, name string, locked bool) {
	if locked {
		k, _, err := registry.CreateKey(root, path, registry.SET_VALUE)
		if err != nil {
			return
		}
		_ = k.SetDWordValue(name, 1)
		_ = k.Close()
		return
	}
	k, err := registry.OpenKey(root, path, registry.SET_VALUE)
	if err != nil {
		return
	}
	_ = k.DeleteValue(name)
	_ = k.Close()
}

func setRegDWORDVal(root registry.Key, path, name string, val uint32) {
	k, _, err := registry.CreateKey(root, path, registry.SET_VALUE)
	if err != nil {
		return
	}
	_ = k.SetDWordValue(name, val)
	_ = k.Close()
}

func loadedUserSIDs() []string {
	k, err := registry.OpenKey(registry.USERS, "", registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return nil
	}
	defer k.Close()
	names, err := k.ReadSubKeyNames(-1)
	if err != nil {
		return nil
	}
	var sids []string
	for _, n := range names {
		if strings.HasPrefix(n, "S-1-5-21-") && !strings.HasSuffix(n, "_Classes") {
			sids = append(sids, n)
		}
	}
	return sids
}

func SetWindowsPolicies(locked bool, internetDisabled bool) {
	if locked {
		_ = exec.Command("taskkill", "/F", "/IM", "taskmgr.exe").Run()
	}

	const (
		sysPol    = `Software\Microsoft\Windows\CurrentVersion\Policies\System`
		expPol    = `Software\Microsoft\Windows\CurrentVersion\Policies\Explorer`
		winSysPol = `SOFTWARE\Policies\Microsoft\Windows\System`
		lmSysPol  = `SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\System`
		lmExpPol  = `SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\Explorer`
	)

	setRegDWORD(registry.LOCAL_MACHINE, lmSysPol, "HideFastUserSwitching", locked)
	setRegDWORD(registry.LOCAL_MACHINE, lmSysPol, "DisableTaskMgr", locked)
	setRegDWORD(registry.LOCAL_MACHINE, lmSysPol, "DisableLockWorkstation", locked)
	setRegDWORD(registry.LOCAL_MACHINE, lmSysPol, "DisableChangePassword", locked)
	setRegDWORD(registry.LOCAL_MACHINE, lmExpPol, "NoLogoff", locked)
	setRegDWORD(registry.LOCAL_MACHINE, lmExpPol, "NoClose", locked)

	if locked {
		setRegDWORDVal(registry.LOCAL_MACHINE, lmSysPol, "ShutdownWithoutLogon", 0)
	} else {
		setRegDWORDVal(registry.LOCAL_MACHINE, lmSysPol, "ShutdownWithoutLogon", 1)
	}

	setRegDWORD(registry.LOCAL_MACHINE, winSysPol, "DontDisplayNetworkSelectionUI", locked || internetDisabled)
	setWindowsPowerButtonBlocked(locked)

	applyUser := func(root registry.Key, prefix string) {
		setRegDWORD(root, prefix+sysPol, "DisableTaskMgr", locked)
		setRegDWORD(root, prefix+sysPol, "DisableLockWorkstation", locked)
		setRegDWORD(root, prefix+sysPol, "DisableChangePassword", locked)
		setRegDWORD(root, prefix+expPol, "NoLogoff", locked)
		setRegDWORD(root, prefix+expPol, "NoClose", locked)
	}
	applyUser(registry.CURRENT_USER, "")
	for _, sid := range loadedUserSIDs() {
		applyUser(registry.USERS, sid+`\`)
	}

	setWindowsKeyboardFilter(locked)
}

func setWindowsPowerButtonBlocked(locked bool) {
	val, sleepVal := "3", "1"
	if locked {
		val, sleepVal = "0", "0"
	}
	_ = exec.Command("powercfg", "/setacvalueindex", "SCHEME_CURRENT", "SUB_BUTTONS", "PBUTTONACTION", val).Run()
	_ = exec.Command("powercfg", "/setdcvalueindex", "SCHEME_CURRENT", "SUB_BUTTONS", "PBUTTONACTION", val).Run()
	_ = exec.Command("powercfg", "/setacvalueindex", "SCHEME_CURRENT", "SUB_BUTTONS", "SBUTTONACTION", sleepVal).Run()
	_ = exec.Command("powercfg", "/setdcvalueindex", "SCHEME_CURRENT", "SUB_BUTTONS", "SBUTTONACTION", sleepVal).Run()
	_ = exec.Command("powercfg", "/setactive", "SCHEME_CURRENT").Run()
}

var (
	winKeyboardFilterKeys = []string{
		"Ctrl+Alt+Del", "Ctrl+Shift+Esc", "Alt+Tab", "Alt+F4", "Ctrl+Esc", "LWin", "RWin",
	}
	winKFEnableOnce sync.Once
)

func ensureWindowsKeyboardFilterEnabled() {
	winKFEnableOnce.Do(func() {
		go func() {
			ps := `
$ErrorActionPreference = 'SilentlyContinue'
$feat = Get-WindowsOptionalFeature -Online -FeatureName 'Client-KeyboardFilter'
if ($feat -and $feat.State -eq 'Disabled') {
  Enable-WindowsOptionalFeature -Online -FeatureName 'Client-KeyboardFilter' -NoRestart -All | Out-Null
}`
			_ = exec.Command("powershell", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", ps).Run()
		}()
	})
}

func setWindowsKeyboardFilter(locked bool) {
	ensureWindowsKeyboardFilterEnabled()
	enabled := "$false"
	if locked {
		enabled = "$true"
	}
	var quoted []string
	for _, k := range winKeyboardFilterKeys {
		quoted = append(quoted, "'"+k+"'")
	}
	ps := fmt.Sprintf(`
$ErrorActionPreference = 'SilentlyContinue'
$ns = 'root\standardcimv2\embedded'
$keys = @(%s)
$existing = Get-CimInstance -Namespace $ns -ClassName WEKF_PredefinedKey
if (-not $existing) { exit 0 }
foreach ($id in $keys) {
  $entry = $existing | Where-Object { $_.Id -eq $id }
  if ($entry) {
    Set-CimInstance -InputObject $entry -Property @{ Enabled = %s } | Out-Null
  }
}`, strings.Join(quoted, ","), enabled)
	_ = exec.Command("powershell", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", ps).Run()
}
