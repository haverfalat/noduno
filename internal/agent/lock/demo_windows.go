//go:build windows

package lock

import (
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

type demoBackBuf struct {
	dc  uintptr
	bmp uintptr
	w   int32
	h   int32
}

var (
	pStretchDIBits       = lockG32.NewProc("StretchDIBits")
	pSetStretchBltMode   = lockG32.NewProc("SetStretchBltMode")
	pDemoCreateCompatDC  = lockG32.NewProc("CreateCompatibleDC")
	pDemoCreateCompatBmp = lockG32.NewProc("CreateCompatibleBitmap")
	pDemoDeleteDC        = lockG32.NewProc("DeleteDC")
	pDemoBitBlt          = lockG32.NewProc("BitBlt")
	pGetClientRect       = lockU32.NewProc("GetClientRect")
	pDemoGetWindowRect   = lockU32.NewProc("GetWindowRect")
	pKillTimer           = lockU32.NewProc("KillTimer")
	demoClassName, _     = syscall.UTF16PtrFromString("NodunoDemoViewerClass")
	demoClassOnce        sync.Once
	demoMu               sync.Mutex
	demoThreadID         uint32
	demoRunning          bool
	demoHWNDs            []uintptr
	demoWindowRects      = map[uintptr]winRECT{}
	demoBackBufs         = map[uintptr]*demoBackBuf{}
	demoActive           bool
	demoMode             string
	demoTitle            string
	demoKbdHook          uintptr
	demoMouseHook        uintptr
	demoFrameW           int
	demoFrameH           int
	demoFrameBGRA        []byte
	demoDecodeOnce       sync.Once
	demoDecodeCh         = make(chan []byte, 1)
)

const (
	wmAppDemoSync  = 0x8002
	wmAppDemoClose = 0x8003
	demoWatchdogID = 77
	dibRGBColors   = 0
	srcCopy        = 0x00CC0020
	halftoneMode   = 4
)

type winBITMAPINFOHEADER struct {
	BiSize          uint32
	BiWidth         int32
	BiHeight        int32
	BiPlanes        uint16
	BiBitCount      uint16
	BiCompression   uint32
	BiSizeImage     uint32
	BiXPelsPerMeter int32
	BiYPelsPerMeter int32
	BiClrUsed       uint32
	BiClrImportant  uint32
}

var demoWndProcCB = syscall.NewCallback(func(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case 0x000F:
		var ps winPAINTSTRUCT
		hdc, _, _ := pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		paintDemoFrame(hwnd, hdc)
		pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case 0x0014:
		return 1
	case 0x0113:
		demoMu.Lock()
		fs := demoActive && demoMode == "fullscreen"
		r, hasRect := demoWindowRects[hwnd]
		demoMu.Unlock()
		if fs {
			if hasRect && (r.Right-r.Left) > 0 && (r.Bottom-r.Top) > 0 {
				var cur winRECT
				pDemoGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&cur)))
				if cur.Left != r.Left || cur.Top != r.Top || (cur.Right-cur.Left) != (r.Right-r.Left) || (cur.Bottom-cur.Top) != (r.Bottom-r.Top) {
					pSetWindowPos.Call(hwnd, ^uintptr(0), uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), 0x0010|0x0008)
				}
			}
			pSetWindowPos.Call(hwnd, ^uintptr(0), 0, 0, 0, 0, 0x0001|0x0002|0x0010)
		}
		return 0
	case 0x0010:
		demoMu.Lock()
		fs := demoActive && demoMode == "fullscreen"
		demoMu.Unlock()
		if fs {
			return 0
		}
		ApplyHelperDemoStop()
		return 0
	}
	ret, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
})

func ensureDemoPumpThread() {
	demoMu.Lock()
	if demoRunning {
		tid := demoThreadID
		demoMu.Unlock()
		if tid != 0 {
			pPostThreadMessageW.Call(uintptr(tid), wmAppDemoSync, 0, 0)
		}
		return
	}
	ready := make(chan struct{})
	demoRunning = true
	demoMu.Unlock()

	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		tid, _, _ := pGetCurrentThreadId.Call()
		demoMu.Lock()
		demoThreadID = uint32(tid)
		demoMu.Unlock()

		hInst, _, _ := pGetModuleHandleW.Call(0)
		demoClassOnce.Do(func() {
			wc := winWNDCLASSEXW{
				CbSize:        uint32(unsafe.Sizeof(winWNDCLASSEXW{})),
				Style:         0,
				LpfnWndProc:   demoWndProcCB,
				HInstance:     hInst,
				LpszClassName: demoClassName,
			}
			pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		})

		close(ready)
		syncDemoWindow(hInst)

		var m lockWinMSG
		for {
			r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
			if int32(r) <= 0 {
				break
			}
			if m.Message == wmAppDemoSync {
				syncDemoWindow(hInst)
				continue
			}
			if m.Message == wmAppDemoClose {
				destroyDemoObjects()
				continue
			}
			pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
			pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
		}
	}()
	<-ready
}

func destroyDemoObjects() {
	for hwnd, bb := range demoBackBufs {
		if bb != nil {
			if bb.bmp != 0 {
				pDeleteObject.Call(bb.bmp)
			}
			if bb.dc != 0 {
				pDemoDeleteDC.Call(bb.dc)
			}
		}
		delete(demoBackBufs, hwnd)
	}
	for _, hwnd := range demoHWNDs {
		pKillTimer.Call(hwnd, demoWatchdogID)
		pDestroyWindow.Call(hwnd)
	}
	demoMu.Lock()
	demoHWNDs = nil
	clear(demoWindowRects)
	demoMu.Unlock()
	if demoKbdHook != 0 {
		pUnhookWindowsHookEx.Call(demoKbdHook)
		demoKbdHook = 0
	}
	if demoMouseHook != 0 {
		pUnhookWindowsHookEx.Call(demoMouseHook)
		demoMouseHook = 0
	}
}

func syncDemoWindow(hInst uintptr) {
	demoMu.Lock()
	active := demoActive
	mode := demoMode
	title := demoTitle
	demoMu.Unlock()

	if !active {
		destroyDemoObjects()
		return
	}
	if title == "" {
		title = "Remote"
	}
	titlePtr, _ := syscall.UTF16PtrFromString(title)

	destroyDemoObjects()

	if mode == "fullscreen" {
		monitors := enumerateWinMonitors()
		var created []uintptr
		for i, mon := range monitors {
			mw := mon.Right - mon.Left
			mh := mon.Bottom - mon.Top
			if mw <= 0 || mh <= 0 {
				continue
			}
			hwnd, _, _ := pCreateWindowExW.Call(
				0x00000008|0x00000080,
				uintptr(unsafe.Pointer(demoClassName)),
				uintptr(unsafe.Pointer(titlePtr)),
				0x80000000|0x10000000,
				uintptr(mon.Left), uintptr(mon.Top), uintptr(mw), uintptr(mh),
				0, 0, hInst, 0,
			)
			if hwnd != 0 {
				created = append(created, hwnd)
				demoMu.Lock()
				demoWindowRects[hwnd] = mon
				demoMu.Unlock()
				pSetTimer.Call(hwnd, demoWatchdogID, 500, 0)
				if i == 0 {
					pSetForegroundWindow.Call(hwnd)
				}
			}
		}
		demoMu.Lock()
		demoHWNDs = created
		demoMu.Unlock()
		demoKbdHook, _, _ = pSetWindowsHookExW.Call(13, lockKbdProcCB, hInst, 0)
		demoMouseHook, _, _ = pSetWindowsHookExW.Call(14, lockMouseProcCB, hInst, 0)
	} else {
		sw, _, _ := pGetSystemMetrics.Call(0)
		sh, _, _ := pGetSystemMetrics.Call(1)
		w := uintptr(960)
		h := uintptr(560)
		x := uintptr(60)
		y := uintptr(60)
		if sw > w {
			x = (sw - w) / 2
		}
		if sh > h {
			y = (sh - h) / 2
		}
		hwnd, _, _ := pCreateWindowExW.Call(
			0x00000008,
			uintptr(unsafe.Pointer(demoClassName)),
			uintptr(unsafe.Pointer(titlePtr)),
			0x00CF0000|0x10000000,
			x, y, w, h,
			0, 0, hInst, 0,
		)
		if hwnd != 0 {
			demoMu.Lock()
			demoHWNDs = []uintptr{hwnd}
			demoMu.Unlock()
		}
	}
}
