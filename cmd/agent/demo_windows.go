//go:build windows

package main

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"noduno/internal/protocol"
)

func runDarwinDemoViewer() {}

func startDemoViewer(cfg protocol.DemoConfig) error {
	setWindowsLockPolicies(cfg.Mode == "fullscreen")
	resp, err := sessionHelperCall(ipcRequest{
		Op:   "demo.start",
		Demo: &cfg,
	}, 10*time.Second)
	if err != nil {
		return err
	}
	if !resp.OK && resp.Error != "" {
		return fmt.Errorf("%s", resp.Error)
	}
	return nil
}

func pushDemoFrame(jpegBytes []byte) error {
	if len(jpegBytes) == 0 {
		return nil
	}
	resp, err := sessionHelperCall(ipcRequest{
		Op:        "demo.frame",
		DemoFrame: jpegBytes,
	}, 5*time.Second)
	if err != nil {
		return err
	}
	if !resp.OK && resp.Error != "" {
		return fmt.Errorf("%s", resp.Error)
	}
	return nil
}

func stopDemoViewer() error {
	st := getDeviceLockState()
	setWindowsLockPolicies(st.ScreenLocked || st.InputLocked || st.MonitorOff)
	_, err := sessionHelperCall(ipcRequest{Op: "demo.stop"}, 5*time.Second)
	return err
}

// --- Session 1+ Interactive Demo Viewer ---

var (
	pStretchDIBits      = lockG32.NewProc("StretchDIBits")
	pSetStretchBltMode  = lockG32.NewProc("SetStretchBltMode")
	pDemoCreateCompatDC = lockG32.NewProc("CreateCompatibleDC")
	pDemoCreateCompatBmp = lockG32.NewProc("CreateCompatibleBitmap")
	pDemoDeleteDC       = lockG32.NewProc("DeleteDC")
	pDemoBitBlt         = lockG32.NewProc("BitBlt")
	pGetClientRect      = lockU32.NewProc("GetClientRect")
	pDemoGetWindowRect  = lockU32.NewProc("GetWindowRect")
	pKillTimer          = lockU32.NewProc("KillTimer")
	demoClassName, _    = syscall.UTF16PtrFromString("NodunoDemoViewerClass")
	demoClassOnce       sync.Once
	demoMu              sync.Mutex
	demoThreadID        uint32
	demoRunning         bool
	demoHWND            uintptr
	demoActive          bool
	demoMode            string
	demoTitle           string
	demoKbdHook         uintptr
	demoMouseHook       uintptr
	demoFrameW          int
	demoFrameH          int
	demoFrameBGRA       []byte // top-down BGRA (rendered with negative biHeight)
	demoBackDC          uintptr
	demoBackBmp         uintptr
	demoBackW           int32
	demoBackH           int32
	demoLastRect        winRECT
	demoDecodeOnce      sync.Once
	demoDecodeCh        = make(chan []byte, 1)
)

const (
	wmAppDemoSync    = 0x8002
	wmAppDemoClose   = 0x8003
	demoWatchdogID   = 77
	dibRGBColors     = 0
	srcCopy          = 0x00CC0020
	halftoneMode     = 4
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
	case 0x000F: // WM_PAINT
		var ps winPAINTSTRUCT
		hdc, _, _ := pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		paintDemoFrame(hwnd, hdc)
		pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case 0x0014: // WM_ERASEBKGND
		return 1
	case 0x0113: // WM_TIMER watchdog
		demoMu.Lock()
		fs := demoActive && demoMode == "fullscreen"
		demoMu.Unlock()
		if fs {
			vx, _, _ := pGetSystemMetrics.Call(76)
			vy, _, _ := pGetSystemMetrics.Call(77)
			vw, _, _ := pGetSystemMetrics.Call(78)
			vh, _, _ := pGetSystemMetrics.Call(79)
			if vw > 0 && vh > 0 {
				var cur winRECT
				pDemoGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&cur)))
				if cur.Left != int32(vx) || cur.Top != int32(vy) || (cur.Right-cur.Left) != int32(vw) || (cur.Bottom-cur.Top) != int32(vh) {
					pSetWindowPos.Call(hwnd, ^uintptr(0), vx, vy, vw, vh, 0x0010|0x0008) // SWP_NOACTIVATE | SWP_NOREDRAW
				}
			}
			fg, _, _ := pGetForegroundWindow.Call()
			if fg != hwnd {
				pSetForegroundWindow.Call(hwnd)
			}
		}
		return 0
	case 0x0010: // WM_CLOSE
		demoMu.Lock()
		fs := demoActive && demoMode == "fullscreen"
		demoMu.Unlock()
		if fs {
			return 0 // block Alt+F4 in fullscreen locked demo
		}
		applyHelperDemoStop()
		return 0
	}
	ret, _, _ := pDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
})

func paintDemoFrame(hwnd, hdc uintptr) {
	var rc winRECT
	pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	cw := rc.Right - rc.Left
	ch := rc.Bottom - rc.Top
	if cw <= 0 || ch <= 0 {
		return
	}

	demoMu.Lock()
	fw, fh := demoFrameW, demoFrameH
	pix := demoFrameBGRA
	demoMu.Unlock()

	// Reuse a cached offscreen compatible DC/bitmap so frames never flash or reallocate GDI objects.
	if demoBackDC == 0 {
		demoBackDC, _, _ = pDemoCreateCompatDC.Call(hdc)
	}
	if demoBackDC != 0 && (demoBackBmp == 0 || demoBackW != cw || demoBackH != ch) {
		if demoBackBmp != 0 {
			pDeleteObject.Call(demoBackBmp)
			demoBackBmp = 0
		}
		demoBackBmp, _, _ = pDemoCreateCompatBmp.Call(hdc, uintptr(cw), uintptr(ch))
		demoBackW = cw
		demoBackH = ch
	}
	if demoBackDC != 0 && demoBackBmp != 0 {
		oldBmp, _, _ := pSelectObject.Call(demoBackDC, demoBackBmp)
		drawTarget := demoBackDC

		blackBrush, _, _ := pCreateSolidBrush.Call(0x00000000)
		if fw > 0 && fh > 0 && len(pix) > 0 {
			dstW := cw
			dstH := (cw * int32(fh)) / int32(fw)
			if dstH > ch {
				dstH = ch
				dstW = (ch * int32(fw)) / int32(fh)
			}
			dstX := (cw - dstW) / 2
			dstY := (ch - dstH) / 2

			// Fill only letterbox margins instead of wiping the whole frame before drawing.
			if dstY > 0 {
				top := winRECT{0, 0, cw, dstY}
				bot := winRECT{0, dstY + dstH, cw, ch}
				pFillRect.Call(drawTarget, uintptr(unsafe.Pointer(&top)), blackBrush)
				pFillRect.Call(drawTarget, uintptr(unsafe.Pointer(&bot)), blackBrush)
			}
			if dstX > 0 {
				left := winRECT{0, 0, dstX, ch}
				right := winRECT{dstX + dstW, 0, cw, ch}
				pFillRect.Call(drawTarget, uintptr(unsafe.Pointer(&left)), blackBrush)
				pFillRect.Call(drawTarget, uintptr(unsafe.Pointer(&right)), blackBrush)
			}

			bmi := winBITMAPINFOHEADER{
				BiSize:        uint32(unsafe.Sizeof(winBITMAPINFOHEADER{})),
				BiWidth:       int32(fw),
				BiHeight:      -int32(fh), // top-down DIB
				BiPlanes:      1,
				BiBitCount:    32,
				BiCompression: 0, // BI_RGB
			}
			pSetStretchBltMode.Call(drawTarget, halftoneMode)
			pStretchDIBits.Call(
				drawTarget,
				uintptr(dstX), uintptr(dstY), uintptr(dstW), uintptr(dstH),
				0, 0, uintptr(fw), uintptr(fh),
				uintptr(unsafe.Pointer(&pix[0])),
				uintptr(unsafe.Pointer(&bmi)),
				dibRGBColors,
				srcCopy,
			)
		} else {
			pFillRect.Call(drawTarget, uintptr(unsafe.Pointer(&rc)), blackBrush)
		}
		pDeleteObject.Call(blackBrush)

		pDemoBitBlt.Call(hdc, 0, 0, uintptr(cw), uintptr(ch), demoBackDC, 0, 0, srcCopy)
		pSelectObject.Call(demoBackDC, oldBmp)
		return
	}
}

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
	if demoBackBmp != 0 {
		pDeleteObject.Call(demoBackBmp)
		demoBackBmp = 0
	}
	if demoBackDC != 0 {
		pDemoDeleteDC.Call(demoBackDC)
		demoBackDC = 0
	}
	demoBackW = 0
	demoBackH = 0
	if demoHWND != 0 {
		pKillTimer.Call(demoHWND, demoWatchdogID)
		pDestroyWindow.Call(demoHWND)
		demoHWND = 0
	}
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

	// Recreate if switching between fullscreen and windowed.
	destroyDemoObjects()

	if mode == "fullscreen" {
		vx, _, _ := pGetSystemMetrics.Call(76)
		vy, _, _ := pGetSystemMetrics.Call(77)
		vw, _, _ := pGetSystemMetrics.Call(78)
		vh, _, _ := pGetSystemMetrics.Call(79)
		if vw <= 0 || vh <= 0 {
			vw, _, _ = pGetSystemMetrics.Call(0)
			vh, _, _ = pGetSystemMetrics.Call(1)
			vx, vy = 0, 0
		}
		hwnd, _, _ := pCreateWindowExW.Call(
			0x00000008|0x00000080, // WS_EX_TOPMOST | WS_EX_TOOLWINDOW
			uintptr(unsafe.Pointer(demoClassName)),
			uintptr(unsafe.Pointer(titlePtr)),
			0x80000000|0x10000000, // WS_POPUP | WS_VISIBLE
			vx, vy, vw, vh,
			0, 0, hInst, 0,
		)
		demoHWND = hwnd
		if hwnd != 0 {
			pSetTimer.Call(hwnd, demoWatchdogID, 500, 0)
			pSetForegroundWindow.Call(hwnd)
		}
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
			0x00000008, // WS_EX_TOPMOST (always-on-top movable window, input unlocked)
			uintptr(unsafe.Pointer(demoClassName)),
			uintptr(unsafe.Pointer(titlePtr)),
			0x00CF0000|0x10000000, // WS_OVERLAPPEDWINDOW | WS_VISIBLE
			x, y, w, h,
			0, 0, hInst, 0,
		)
		demoHWND = hwnd
	}
}

func applyHelperDemoStart(cfg protocol.DemoConfig) error {
	mode := strings.ToLower(strings.TrimSpace(cfg.Mode))
	if mode != "fullscreen" {
		mode = "window"
	}
	demoMu.Lock()
	demoActive = true
	demoMode = mode
	demoTitle = strings.TrimSpace(cfg.Title)
	demoMu.Unlock()
	ensureDemoPumpThread()
	return nil
}

func applyHelperDemoFrame(jpegBytes []byte) error {
	if len(jpegBytes) == 0 {
		return nil
	}
	demoDecodeOnce.Do(func() {
		go func() {
			for frameBytes := range demoDecodeCh {
				decodeAndPaintDemoFrame(frameBytes)
			}
		}()
	})
	// Keep only the newest frame so IPC and WebSocket never build a laggy backlog.
	select {
	case <-demoDecodeCh:
	default:
	}
	select {
	case demoDecodeCh <- jpegBytes:
	default:
	}
	return nil
}

func decodeAndPaintDemoFrame(jpegBytes []byte) {
	img, err := jpeg.Decode(bytes.NewReader(jpegBytes))
	if err != nil {
		return
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	bgra := make([]byte, w*h*4)
	switch src := img.(type) {
	case *image.YCbCr:
		yBase := src.Y
		cbBase := src.Cb
		crBase := src.Cr
		yStride := src.YStride
		cStride := src.CStride
		sr := src.SubsampleRatio
		di := 0
		for y := 0; y < h; y++ {
			yi := (y + b.Min.Y - src.Rect.Min.Y) * yStride
			cy := y + b.Min.Y - src.Rect.Min.Y
			switch sr {
			case image.YCbCrSubsampleRatio420, image.YCbCrSubsampleRatio440:
				cy /= 2
			}
			ciRow := cy * cStride
			for x := 0; x < w; x++ {
				cx := x + b.Min.X - src.Rect.Min.X
				yy := int32(yBase[yi+cx]) * 0x10101
				switch sr {
				case image.YCbCrSubsampleRatio420, image.YCbCrSubsampleRatio422:
					cx /= 2
				case image.YCbCrSubsampleRatio411, image.YCbCrSubsampleRatio410:
					cx /= 4
				}
				cb := int32(cbBase[ciRow+cx]) - 128
				cr := int32(crBase[ciRow+cx]) - 128
				r := (yy + 91881*cr) >> 16
				g := (yy - 22554*cb - 46802*cr) >> 16
				bl := (yy + 116130*cb) >> 16
				if r < 0 {
					r = 0
				} else if r > 255 {
					r = 255
				}
				if g < 0 {
					g = 0
				} else if g > 255 {
					g = 255
				}
				if bl < 0 {
					bl = 0
				} else if bl > 255 {
					bl = 255
				}
				bgra[di+0] = byte(bl)
				bgra[di+1] = byte(g)
				bgra[di+2] = byte(r)
				bgra[di+3] = 255
				di += 4
			}
		}
	default:
		i := 0
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				r, g, bl, a := src.At(x, y).RGBA()
				bgra[i+0] = uint8(bl >> 8)
				bgra[i+1] = uint8(g >> 8)
				bgra[i+2] = uint8(r >> 8)
				bgra[i+3] = uint8(a >> 8)
				i += 4
			}
		}
	}

	demoMu.Lock()
	demoFrameW = w
	demoFrameH = h
	demoFrameBGRA = bgra
	hwnd := demoHWND
	demoMu.Unlock()

	if hwnd != 0 {
		pInvalidateRect.Call(hwnd, 0, 0)
	}
}

func applyHelperDemoStop() {
	demoMu.Lock()
	demoActive = false
	demoFrameBGRA = nil
	tid := demoThreadID
	demoMu.Unlock()
	if tid != 0 {
		pPostThreadMessageW.Call(uintptr(tid), wmAppDemoClose, 0, 0)
	}
}
