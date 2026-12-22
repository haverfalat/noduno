//go:build windows

package main

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"noduno/internal/protocol"

	"golang.org/x/sys/windows/registry"
)

const (
	winFirewallAllowV4 = "NodunoAllowAPIv4"
	winFirewallRuleV4  = "NodunoBlockInternet"
	winFirewallRuleV6  = "NodunoBlockInternet6"
	winRouteBackupPath = `C:\ProgramData\Noduno\routes_backup.json`
)

type savedWinRoute struct {
	NextHop        string `json:"NextHop"`
	InterfaceIndex int    `json:"InterfaceIndex"`
}

func applyPlatformLock(st protocol.DeviceLockState, allowedAPI []net.IP) error {
	// 1. Internet lock: Windows Firewall (all profiles ON) + default route removal with /32 API host routes.
	_ = exec.Command("netsh", "advfirewall", "firewall", "delete", "rule", "name="+winFirewallAllowV4).Run()
	_ = exec.Command("netsh", "advfirewall", "firewall", "delete", "rule", "name="+winFirewallRuleV4).Run()
	_ = exec.Command("netsh", "advfirewall", "firewall", "delete", "rule", "name="+winFirewallRuleV6).Run()

	if st.InternetDisabled {
		if len(allowedAPI) == 0 {
			return fmt.Errorf("refusing to disable internet: unable to resolve Noduno API server IP")
		}

		// Layer A: Routing table - save default gateways, pin /32 host routes to API, delete 0.0.0.0/0.
		_ = lockWindowsRoutes(allowedAPI)

		// Layer B: Windows Defender Firewall - ensure all profiles are ON, then block all non-API IPs.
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

	// 2. Machine-wide policy hardening against Task Manager / Fast User Switching /
	// Ctrl+Alt+Del Power, Sign-out, and Network/Wi-Fi UI bypass.
	setWindowsLockPolicies(st.ScreenLocked || st.InputLocked || st.MonitorOff, st.InternetDisabled)

	// 3. Desktop overlay, input lock, and monitor blackout in active interactive session.
	resp, err := sessionHelperCall(ipcRequest{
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

func lockWindowsRoutes(allowedAPI []net.IP) error {
	_ = os.MkdirAll(filepath.Dir(winRouteBackupPath), 0755)
	var routes []savedWinRoute
	if raw, err := os.ReadFile(winRouteBackupPath); err == nil {
		_ = json.Unmarshal(raw, &routes)
	}
	if len(routes) == 0 {
		ps := `Get-NetRoute -DestinationPrefix '0.0.0.0/0' -ErrorAction SilentlyContinue | Select-Object NextHop,InterfaceIndex | ConvertTo-Json -Compress`
		out, err := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", ps).Output()
		if err != nil {
			return err
		}
		trimmed := strings.TrimSpace(string(out))
		if trimmed == "" {
			return fmt.Errorf("no default IPv4 route found")
		}
		if strings.HasPrefix(trimmed, "[") {
			_ = json.Unmarshal([]byte(trimmed), &routes)
		} else {
			var single savedWinRoute
			if json.Unmarshal([]byte(trimmed), &single) == nil && single.NextHop != "" {
				routes = []savedWinRoute{single}
			}
		}
		if len(routes) > 0 {
			if b, err := json.Marshal(routes); err == nil {
				_ = os.WriteFile(winRouteBackupPath, b, 0600)
			}
		}
	}
	if len(routes) == 0 {
		return fmt.Errorf("no default route captured")
	}
	gw := routes[0]
	for _, ip := range allowedAPI {
		if ip4 := ip.To4(); ip4 != nil {
			_ = exec.Command("route", "add", ip4.String(), "mask", "255.255.255.255", gw.NextHop, "if", fmt.Sprintf("%d", gw.InterfaceIndex)).Run()
		}
	}
	_ = exec.Command("route", "delete", "0.0.0.0").Run()
	return nil
}

func restoreWindowsRoutes(allowedAPI []net.IP) {
	raw, err := os.ReadFile(winRouteBackupPath)
	if err != nil {
		return
	}
	var routes []savedWinRoute
	if json.Unmarshal(raw, &routes) != nil {
		return
	}
	for _, r := range routes {
		if r.NextHop != "" && r.InterfaceIndex > 0 {
			_ = exec.Command("route", "add", "0.0.0.0", "mask", "0.0.0.0", r.NextHop, "if", fmt.Sprintf("%d", r.InterfaceIndex)).Run()
		}
	}
	for _, ip := range allowedAPI {
		if ip4 := ip.To4(); ip4 != nil {
			_ = exec.Command("route", "delete", ip4.String()).Run()
		}
	}
	_ = os.Remove(winRouteBackupPath)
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

func setWindowsLockPolicies(locked bool, internetDisabled bool) {
	if locked {
		_ = exec.Command("taskkill", "/F", "/IM", "taskmgr.exe").Run()
	}

	const (
		sysPol      = `Software\Microsoft\Windows\CurrentVersion\Policies\System`
		expPol      = `Software\Microsoft\Windows\CurrentVersion\Policies\Explorer`
		winSysPol   = `SOFTWARE\Policies\Microsoft\Windows\System`
		lmSysPol    = `SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\System`
		lmExpPol    = `SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\Explorer`
	)

	// Machine-wide policies enforced on both the user desktop and the Winlogon Ctrl+Alt+Del (SAS) screen.
	setRegDWORD(registry.LOCAL_MACHINE, lmSysPol, "HideFastUserSwitching", locked)
	setRegDWORD(registry.LOCAL_MACHINE, lmSysPol, "DisableTaskMgr", locked)
	setRegDWORD(registry.LOCAL_MACHINE, lmSysPol, "DisableLockWorkstation", locked)
	setRegDWORD(registry.LOCAL_MACHINE, lmSysPol, "DisableChangePassword", locked)
	setRegDWORD(registry.LOCAL_MACHINE, lmExpPol, "NoLogoff", locked)
	setRegDWORD(registry.LOCAL_MACHINE, lmExpPol, "NoClose", locked) // Removes Shutdown / Restart / Sleep from CAD & Start Menu

	// Hide Power button on the Sign-In / Lock / Ctrl+Alt+Del screen (Windows default is 1).
	if locked {
		setRegDWORDVal(registry.LOCAL_MACHINE, lmSysPol, "ShutdownWithoutLogon", 0)
	} else {
		setRegDWORDVal(registry.LOCAL_MACHINE, lmSysPol, "ShutdownWithoutLogon", 1)
	}

	// Hide the Wi-Fi / Network / Airplane Mode selector UI on the Lock / Sign-In / Ctrl+Alt+Del screen.
	setRegDWORD(registry.LOCAL_MACHINE, winSysPol, "DontDisplayNetworkSelectionUI", locked || internetDisabled)

	// Disable short presses of the physical power button while locked (hard 5s ACPI hold cannot be blocked by any OS).
	setWindowsPowerButtonBlocked(locked)

	// Per-user Ctrl+Alt+Del SAS policies (Task Manager, Lock, Change Password, Sign out, Shutdown/Restart/Sleep)
	// applied directly via native Win32 registry APIs (no PowerShell/reg.exe subprocesses).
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

	// Best-effort kernel-level suppression of Ctrl+Alt+Del itself via Microsoft's built-in Keyboard Filter
	// (available on Windows Enterprise, Education, and IoT Enterprise when Client-KeyboardFilter is enabled).
	setWindowsKeyboardFilter(locked)
}

func setWindowsPowerButtonBlocked(locked bool) {
	// PBUTTONACTION: 0 = Do nothing, 3 = Shut down (default on desktops).
	// Also set SLEEPBUTTONACTION (96996bc0-ad50-47ec-923b-6f41874dd9eb) = 0 while locked.
	val := "3"
	sleepVal := "1"
	if locked {
		val = "0"
		sleepVal = "0"
	}
	_ = exec.Command("powercfg", "/setacvalueindex", "SCHEME_CURRENT", "SUB_BUTTONS", "PBUTTONACTION", val).Run()
	_ = exec.Command("powercfg", "/setdcvalueindex", "SCHEME_CURRENT", "SUB_BUTTONS", "PBUTTONACTION", val).Run()
	_ = exec.Command("powercfg", "/setacvalueindex", "SCHEME_CURRENT", "SUB_BUTTONS", "SBUTTONACTION", sleepVal).Run()
	_ = exec.Command("powercfg", "/setdcvalueindex", "SCHEME_CURRENT", "SUB_BUTTONS", "SBUTTONACTION", sleepVal).Run()
	_ = exec.Command("powercfg", "/setactive", "SCHEME_CURRENT").Run()
}

var (
	winKeyboardFilterKeys = []string{
		"Ctrl+Alt+Del",
		"Ctrl+Shift+Esc",
		"Alt+Tab",
		"Alt+F4",
		"Ctrl+Esc",
		"LWin",
		"RWin",
	}
	winKFEnableOnce sync.Once
)

// ensureWindowsKeyboardFilterEnabled enables Microsoft's built-in signed Keyboard Filter
// optional feature automatically on Windows Enterprise/Education/IoT Enterprise without
// requiring any manual operator command. It is a no-op if already enabled or unavailable
// on the current edition (e.g. Home/Pro).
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

// --- Interactive Session Helper Desktop Lock (Session 1+) ---

var (
	lockU32 = syscall.NewLazyDLL("user32.dll")
	lockG32 = syscall.NewLazyDLL("gdi32.dll")
	lockK32 = syscall.NewLazyDLL("kernel32.dll")

	pGetModuleHandleW    = lockK32.NewProc("GetModuleHandleW")
	pGetCurrentThreadId  = lockK32.NewProc("GetCurrentThreadId")
	pRegisterClassExW    = lockU32.NewProc("RegisterClassExW")
	pCreateWindowExW     = lockU32.NewProc("CreateWindowExW")
	pDestroyWindow       = lockU32.NewProc("DestroyWindow")
	pShowWindow          = lockU32.NewProc("ShowWindow")
	pInvalidateRect      = lockU32.NewProc("InvalidateRect")
	pSetWindowPos        = lockU32.NewProc("SetWindowPos")
	pSetForegroundWindow = lockU32.NewProc("SetForegroundWindow")
	pSetTimer            = lockU32.NewProc("SetTimer")
	pDefWindowProcW      = lockU32.NewProc("DefWindowProcW")
	pBeginPaint          = lockU32.NewProc("BeginPaint")
	pEndPaint            = lockU32.NewProc("EndPaint")
	pFillRect            = lockU32.NewProc("FillRect")
	pDrawTextW           = lockU32.NewProc("DrawTextW")
	pGetSystemMetrics    = lockU32.NewProc("GetSystemMetrics")
	pGetMessageW         = lockU32.NewProc("GetMessageW")
	pTranslateMessage    = lockU32.NewProc("TranslateMessage")
	pDispatchMessageW    = lockU32.NewProc("DispatchMessageW")
	pPostThreadMessageW  = lockU32.NewProc("PostThreadMessageW")
	pPostMessageW        = lockU32.NewProc("PostMessageW")
	pEnumDisplayMonitors = lockU32.NewProc("EnumDisplayMonitors")
	pSetWindowsHookExW   = lockU32.NewProc("SetWindowsHookExW")
	pUnhookWindowsHookEx = lockU32.NewProc("UnhookWindowsHookEx")
	pCallNextHookEx      = lockU32.NewProc("CallNextHookEx")
	pMouseEvent          = lockU32.NewProc("mouse_event")
	pCreateSolidBrush    = lockG32.NewProc("CreateSolidBrush")
	pCreatePen           = lockG32.NewProc("CreatePen")
	pSelectObject        = lockG32.NewProc("SelectObject")
	pDeleteObject        = lockG32.NewProc("DeleteObject")
	pRoundRect           = lockG32.NewProc("RoundRect")
	pArc                 = lockG32.NewProc("Arc")
	pEllipse             = lockG32.NewProc("Ellipse")
	pCreateFontW         = lockG32.NewProc("CreateFontW")
	pSetTextColor        = lockG32.NewProc("SetTextColor")
	pSetBkMode           = lockG32.NewProc("SetBkMode")
	pGetStockObject      = lockG32.NewProc("GetStockObject")
)

type winRECT struct{ Left, Top, Right, Bottom int32 }
type winPOINT struct{ X, Y int32 }
type lockWinMSG struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      winPOINT
}
type winPAINTSTRUCT struct {
	Hdc        uintptr
	FErase     int32
	RcPaint    winRECT
	FRestore   int32
	FIncUpdate int32
	Rgb        [32]byte
}
type winWNDCLASSEXW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}
type kbdLLHookStruct struct {
	VkCode      uint32
	ScanCode    uint32
	Flags       uint32
	Time        uint32
	DwExtraInfo uintptr
}
type msLLHookStruct struct {
	Pt          winPOINT
	MouseData   uint32
	Flags       uint32
	Time        uint32
	DwExtraInfo uintptr
}

var (
	helperLockMu        sync.Mutex
	helperLockState     protocol.DeviceLockState
	helperLockThreadID  uint32
	helperLockRunning   bool
	helperOverlayHWNDs  []uintptr
	helperOverlayRects  = map[uintptr]winRECT{}
	helperKbdHook       uintptr
	helperMouseHook     uintptr
	helperClassOnce     sync.Once
	helperClassName, _  = syscall.UTF16PtrFromString("NodunoLockOverlayClass")
	enumMonMu           sync.Mutex
	enumMonResults      []winRECT
	enumMonitorsCB      = syscall.NewCallback(func(hMonitor, hdcMonitor uintptr, lprcMonitor *winRECT, dwData uintptr) uintptr {
		if lprcMonitor != nil {
			enumMonResults = append(enumMonResults, *lprcMonitor)
		}
		return 1
	})
)

func enumerateWinMonitors() []winRECT {
	enumMonMu.Lock()
	defer enumMonMu.Unlock()
	enumMonResults = enumMonResults[:0]
	pEnumDisplayMonitors.Call(0, 0, enumMonitorsCB, 0)
	if len(enumMonResults) == 0 {
		sw, _, _ := pGetSystemMetrics.Call(0)
		sh, _, _ := pGetSystemMetrics.Call(1)
		if sw > 0 && sh > 0 {
			return []winRECT{{Left: 0, Top: 0, Right: int32(sw), Bottom: int32(sh)}}
		}
		return []winRECT{{Left: 0, Top: 0, Right: 1280, Bottom: 720}}
	}
	out := make([]winRECT, len(enumMonResults))
	copy(out, enumMonResults)
	return out
}

const (
	wmAppSyncLock     = 0x8001
	winLockWatchdogID = 42
	hwndBroadcast     = 0xffff
	wmSysCommand      = 0x0112
	scMonitorPower    = 0xF170
)

var (
	lockWndProcCB = syscall.NewCallback(func(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
		switch msg {
		case 0x000F: // WM_PAINT
			var ps winPAINTSTRUCT
			hdc, _, _ := pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
			paintLockOverlay(hwnd, hdc, ps.RcPaint)
			pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
			return 0
		case 0x0014: // WM_ERASEBKGND
			return 1
		case 0x0113: // WM_TIMER watchdog
			helperLockMu.Lock()
			st := helperLockState
			r, hasRect := helperOverlayRects[hwnd]
			helperLockMu.Unlock()
			if st.ScreenLocked || st.MonitorOff {
				if hasRect && (r.Right-r.Left) > 0 && (r.Bottom-r.Top) > 0 {
					pSetWindowPos.Call(hwnd, ^uintptr(0), uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), 0x0040)
				}
				pSetForegroundWindow.Call(hwnd)
			}
			if st.MonitorOff {
				pPostMessageW.Call(hwndBroadcast, wmSysCommand, scMonitorPower, 2)
			}
			return 0
		case 0x0010: // WM_CLOSE (prevent Alt+F4 closing the lock overlay)
			return 0
		}
		ret, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
		return ret
	})

	lockKbdProcCB = syscall.NewCallback(func(nCode int32, wParam, lParam uintptr) uintptr {
		if nCode >= 0 && lParam != 0 {
			info := (*kbdLLHookStruct)(unsafe.Pointer(lParam))
			// Allow injected input (from Admin remote control) to pass through!
			if info.Flags&0x10 == 0 {
				return 1
			}
		}
		ret, _, _ := pCallNextHookEx.Call(0, uintptr(nCode), wParam, lParam)
		return ret
	})

	lockMouseProcCB = syscall.NewCallback(func(nCode int32, wParam, lParam uintptr) uintptr {
		if nCode >= 0 && lParam != 0 {
			info := (*msLLHookStruct)(unsafe.Pointer(lParam))
			// Allow injected input (from Admin remote control) to pass through!
			if info.Flags&0x01 == 0 {
				return 1
			}
		}
		ret, _, _ := pCallNextHookEx.Call(0, uintptr(nCode), wParam, lParam)
		return ret
	})
)

func paintLockOverlay(hwnd, hdc uintptr, rc winRECT) {
	helperLockMu.Lock()
	st := helperLockState
	helperLockMu.Unlock()

	// MonitorOff: pure pitch-black blackout so monitor appears completely disabled.
	if st.MonitorOff {
		blackBrush, _, _ := pCreateSolidBrush.Call(0x00000000)
		pFillRect.Call(hdc, uintptr(unsafe.Pointer(&rc)), blackBrush)
		pDeleteObject.Call(blackBrush)
		return
	}

	bgBrush, _, _ := pCreateSolidBrush.Call(0x00170F0B) // BGR #0B0F17
	pFillRect.Call(hdc, uintptr(unsafe.Pointer(&rc)), bgBrush)
	pDeleteObject.Call(bgBrush)

	w := rc.Right - rc.Left
	h := rc.Bottom - rc.Top
	cx := w / 2
	cy := h/2 - 40

	// Draw padlock shackle & body.
	pen, _, _ := pCreatePen.Call(0, 6, 0x00F6823B) // BGR #3B82F6
	oldPen, _, _ := pSelectObject.Call(hdc, pen)
	nullBrush, _, _ := pGetStockObject.Call(5) // NULL_BRUSH
	oldBrush, _, _ := pSelectObject.Call(hdc, nullBrush)
	pArc.Call(hdc, uintptr(cx-26), uintptr(cy-72), uintptr(cx+26), uintptr(cy-12),
		uintptr(cx+26), uintptr(cy-42), uintptr(cx-26), uintptr(cy-42))
	pSelectObject.Call(hdc, oldBrush)
	pSelectObject.Call(hdc, oldPen)
	pDeleteObject.Call(pen)

	bodyBrush, _, _ := pCreateSolidBrush.Call(0x00F6823B)
	bodyPen, _, _ := pCreatePen.Call(0, 2, 0x00F6823B)
	oldPen, _, _ = pSelectObject.Call(hdc, bodyPen)
	oldBrush, _, _ = pSelectObject.Call(hdc, bodyBrush)
	pRoundRect.Call(hdc, uintptr(cx-40), uintptr(cy-36), uintptr(cx+40), uintptr(cy+32), 14, 14)
	pSelectObject.Call(hdc, oldBrush)
	pSelectObject.Call(hdc, oldPen)
	pDeleteObject.Call(bodyBrush)
	pDeleteObject.Call(bodyPen)

	// Keyhole dot.
	holeBrush, _, _ := pCreateSolidBrush.Call(0x00170F0B)
	oldBrush, _, _ = pSelectObject.Call(hdc, holeBrush)
	pEllipse.Call(hdc, uintptr(cx-8), uintptr(cy-12), uintptr(cx+8), uintptr(cy+4))
	pSelectObject.Call(hdc, oldBrush)
	pDeleteObject.Call(holeBrush)

	pSetBkMode.Call(hdc, 1) // TRANSPARENT

	fontName, _ := syscall.UTF16PtrFromString("Segoe UI")
	titleFont, _, _ := pCreateFontW.Call(36, 0, 0, 0, 700, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(fontName)))
	oldFont, _, _ := pSelectObject.Call(hdc, titleFont)
	pSetTextColor.Call(hdc, 0x00F8FAFC)
	titleRect := winRECT{Left: 40, Top: cy + 52, Right: w - 40, Bottom: cy + 104}
	titlePtr, _ := syscall.UTF16PtrFromString("Screen Locked")
	pDrawTextW.Call(hdc, uintptr(unsafe.Pointer(titlePtr)), ^uintptr(0), uintptr(unsafe.Pointer(&titleRect)), 0x1|0x10)
	pSelectObject.Call(hdc, oldFont)
	pDeleteObject.Call(titleFont)

	msgText := strings.TrimSpace(st.LockMessage)
	if msgText == "" {
		msgText = "This workstation has been locked by your administrator."
	}
	subFont, _, _ := pCreateFontW.Call(22, 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(fontName)))
	oldFont, _, _ = pSelectObject.Call(hdc, subFont)
	pSetTextColor.Call(hdc, 0x00B8A394)
	subRect := winRECT{Left: 80, Top: cy + 112, Right: w - 80, Bottom: h - 40}
	subPtr, _ := syscall.UTF16PtrFromString(msgText)
	pDrawTextW.Call(hdc, uintptr(unsafe.Pointer(subPtr)), ^uintptr(0), uintptr(unsafe.Pointer(&subRect)), 0x1|0x10)
	pSelectObject.Call(hdc, oldFont)
	pDeleteObject.Call(subFont)
}

func ensureLockPumpThread() {
	helperLockMu.Lock()
	if helperLockRunning {
		tid := helperLockThreadID
		helperLockMu.Unlock()
		if tid != 0 {
			pPostThreadMessageW.Call(uintptr(tid), wmAppSyncLock, 0, 0)
		}
		return
	}
	ready := make(chan struct{})
	helperLockRunning = true
	helperLockMu.Unlock()

	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		tid, _, _ := pGetCurrentThreadId.Call()
		helperLockMu.Lock()
		helperLockThreadID = uint32(tid)
		helperLockMu.Unlock()

		hInst, _, _ := pGetModuleHandleW.Call(0)
		helperClassOnce.Do(func() {
			wc := winWNDCLASSEXW{
				CbSize:        uint32(unsafe.Sizeof(winWNDCLASSEXW{})),
				Style:         0x0001 | 0x0002,
				LpfnWndProc:   lockWndProcCB,
				HInstance:     hInst,
				LpszClassName: helperClassName,
			}
			pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		})

		close(ready)
		syncHelperLockObjects(hInst)

		var m lockWinMSG
		for {
			r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
			if int32(r) <= 0 {
				break
			}
			if m.Message == wmAppSyncLock {
				syncHelperLockObjects(hInst)
				continue
			}
			pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
			pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
		}
	}()
	<-ready
}

func syncHelperLockObjects(hInst uintptr) {
	helperLockMu.Lock()
	st := helperLockState
	helperLockMu.Unlock()

	// Show one topmost overlay window per monitor so each display renders centered at its own resolution.
	if st.ScreenLocked || st.MonitorOff {
		monitors := enumerateWinMonitors()
		for _, h := range helperOverlayHWNDs {
			pDestroyWindow.Call(h)
		}
		helperOverlayHWNDs = nil
		helperLockMu.Lock()
		clear(helperOverlayRects)
		helperLockMu.Unlock()

		title, _ := syscall.UTF16PtrFromString("Noduno Screen Lock")
		for i, mon := range monitors {
			mw := mon.Right - mon.Left
			mh := mon.Bottom - mon.Top
			if mw <= 0 || mh <= 0 {
				continue
			}
			hwnd, _, _ := pCreateWindowExW.Call(
				0x00000008|0x00000080, // WS_EX_TOPMOST | WS_EX_TOOLWINDOW
				uintptr(unsafe.Pointer(helperClassName)),
				uintptr(unsafe.Pointer(title)),
				0x80000000|0x10000000, // WS_POPUP | WS_VISIBLE
				uintptr(mon.Left), uintptr(mon.Top), uintptr(mw), uintptr(mh),
				0, 0, hInst, 0,
			)
			if hwnd != 0 {
				helperOverlayHWNDs = append(helperOverlayHWNDs, hwnd)
				helperLockMu.Lock()
				helperOverlayRects[hwnd] = mon
				helperLockMu.Unlock()
				if i == 0 {
					pSetTimer.Call(hwnd, winLockWatchdogID, 500, 0)
					pSetForegroundWindow.Call(hwnd)
				} else {
					pSetTimer.Call(hwnd, winLockWatchdogID, 500, 0)
				}
				pShowWindow.Call(hwnd, 5)
				pInvalidateRect.Call(hwnd, 0, 1)
			}
		}
	} else if len(helperOverlayHWNDs) > 0 {
		for _, h := range helperOverlayHWNDs {
			pDestroyWindow.Call(h)
		}
		helperOverlayHWNDs = nil
		helperLockMu.Lock()
		clear(helperOverlayRects)
		helperLockMu.Unlock()
	}

	// Lock physical input when InputLocked OR MonitorOff is active so student cannot wake/bypass.
	if st.InputLocked || st.MonitorOff {
		if helperKbdHook == 0 {
			h, _, _ := pSetWindowsHookExW.Call(13, lockKbdProcCB, hInst, 0)
			helperKbdHook = h
		}
		if helperMouseHook == 0 {
			h, _, _ := pSetWindowsHookExW.Call(14, lockMouseProcCB, hInst, 0)
			helperMouseHook = h
		}
	} else {
		if helperKbdHook != 0 {
			pUnhookWindowsHookEx.Call(helperKbdHook)
			helperKbdHook = 0
		}
		if helperMouseHook != 0 {
			pUnhookWindowsHookEx.Call(helperMouseHook)
			helperMouseHook = 0
		}
	}
}

func applyHelperLockState(st protocol.DeviceLockState) error {
	helperLockMu.Lock()
	prevMonitorOff := helperLockState.MonitorOff
	helperLockState = st
	helperLockMu.Unlock()

	ensureLockPumpThread()

	if st.MonitorOff {
		pPostMessageW.Call(hwndBroadcast, wmSysCommand, scMonitorPower, 2)
	} else if prevMonitorOff {
		pPostMessageW.Call(hwndBroadcast, wmSysCommand, scMonitorPower, ^uintptr(0))
		pMouseEvent.Call(0x0001, 1, 0, 0, 0)
	}
	return nil
}
