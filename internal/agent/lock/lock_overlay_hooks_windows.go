//go:build windows

package lock

import (
	"syscall"
	"unsafe"
)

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
		case 0x000F:
			var ps winPAINTSTRUCT
			hdc, _, _ := pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
			paintLockOverlay(hwnd, hdc, ps.RcPaint)
			pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
			return 0
		case 0x0014:
			return 1
		case 0x0113:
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
		case 0x0010:
			return 0
		}
		ret, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
		return ret
	})

	lockKbdProcCB = syscall.NewCallback(func(nCode int32, wParam, lParam uintptr) uintptr {
		if nCode >= 0 && lParam != 0 {
			info := (*kbdLLHookStruct)(unsafe.Pointer(lParam))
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
			if info.Flags&0x01 == 0 {
				return 1
			}
		}
		ret, _, _ := pCallNextHookEx.Call(0, uintptr(nCode), wParam, lParam)
		return ret
	})
)
