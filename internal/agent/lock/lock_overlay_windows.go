//go:build windows

package lock

import (
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"noduno/pkg/protocol"
)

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
	helperLockMu       sync.Mutex
	helperLockState    protocol.DeviceLockState
	helperLockThreadID uint32
	helperLockRunning  bool
	helperOverlayHWNDs []uintptr
	helperOverlayRects = map[uintptr]winRECT{}
	helperKbdHook      uintptr
	helperMouseHook    uintptr
	helperClassOnce    sync.Once
	helperClassName, _ = syscall.UTF16PtrFromString("NodunoLockOverlayClass")
	enumMonMu          sync.Mutex
	enumMonResults     []winRECT
	enumMonitorsCB     = syscall.NewCallback(func(hMonitor, hdcMonitor uintptr, lprcMonitor *winRECT, dwData uintptr) uintptr {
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
		SyncHelperObjects(hInst)

		var m lockWinMSG
		for {
			r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
			if int32(r) <= 0 {
				break
			}
			if m.Message == wmAppSyncLock {
				SyncHelperObjects(hInst)
				continue
			}
			pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
			pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
		}
	}()
	<-ready
}

func SyncHelperObjects(hInst uintptr) {
	helperLockMu.Lock()
	st := helperLockState
	helperLockMu.Unlock()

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
			mw, mh := mon.Right-mon.Left, mon.Bottom-mon.Top
			if mw <= 0 || mh <= 0 {
				continue
			}
			hwnd, _, _ := pCreateWindowExW.Call(
				0x00000008|0x00000080,
				uintptr(unsafe.Pointer(helperClassName)),
				uintptr(unsafe.Pointer(title)),
				0x80000000|0x10000000,
				uintptr(mon.Left), uintptr(mon.Top), uintptr(mw), uintptr(mh),
				0, 0, hInst, 0,
			)
			if hwnd != 0 {
				helperOverlayHWNDs = append(helperOverlayHWNDs, hwnd)
				helperLockMu.Lock()
				helperOverlayRects[hwnd] = mon
				helperLockMu.Unlock()
				pSetTimer.Call(hwnd, winLockWatchdogID, 500, 0)
				if i == 0 {
					pSetForegroundWindow.Call(hwnd)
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

func ApplyHelperState(st protocol.DeviceLockState) error {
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
