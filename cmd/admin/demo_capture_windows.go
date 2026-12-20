//go:build windows

package main

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

var (
	demoWinU32 = syscall.NewLazyDLL("user32.dll")
	demoWinG32 = syscall.NewLazyDLL("gdi32.dll")

	pDemoGetDC            = demoWinU32.NewProc("GetDC")
	pDemoGetWindowDC      = demoWinU32.NewProc("GetWindowDC")
	pDemoReleaseDC        = demoWinU32.NewProc("ReleaseDC")
	pDemoGetSystemMetrics = demoWinU32.NewProc("GetSystemMetrics")
	pDemoEnumWindows      = demoWinU32.NewProc("EnumWindows")
	pDemoIsWindowVisible  = demoWinU32.NewProc("IsWindowVisible")
	pDemoGetWindowTextW   = demoWinU32.NewProc("GetWindowTextW")
	pDemoGetWindowRect    = demoWinU32.NewProc("GetWindowRect")
	pDemoPrintWindow      = demoWinU32.NewProc("PrintWindow")
	pDemoCreateCompatDC   = demoWinG32.NewProc("CreateCompatibleDC")
	pDemoDeleteDC         = demoWinG32.NewProc("DeleteDC")
	pDemoCreateDIBSection = demoWinG32.NewProc("CreateDIBSection")
	pDemoSelectObject     = demoWinG32.NewProc("SelectObject")
	pDemoDeleteObject     = demoWinG32.NewProc("DeleteObject")
	pDemoBitBlt           = demoWinG32.NewProc("BitBlt")
	pDemoGdiFlush         = demoWinG32.NewProc("GdiFlush")
)

type demoWinRect struct{ Left, Top, Right, Bottom int32 }

type demoBitmapInfoHeader struct {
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

func listLocalCastSources() []castSource {
	w, _, _ := pDemoGetSystemMetrics.Call(0)
	h, _, _ := pDemoGetSystemMetrics.Call(1)
	sources := []castSource{{ID: "display:0", Label: fmt.Sprintf("Primary Display (%dx%d)", w, h)}}

	cb := syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		vis, _, _ := pDemoIsWindowVisible.Call(hwnd)
		if vis == 0 {
			return 1
		}
		var buf [256]uint16
		n, _, _ := pDemoGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if n == 0 {
			return 1
		}
		title := strings.TrimSpace(syscall.UTF16ToString(buf[:n]))
		if title == "" {
			return 1
		}
		sources = append(sources, castSource{
			ID:    fmt.Sprintf("window:%d", hwnd),
			Label: "Window: " + title,
		})
		if len(sources) >= 40 {
			return 0
		}
		return 1
	})
	pDemoEnumWindows.Call(cb, 0)
	return sources
}

func hasLocalScreenCapturePermission() bool     { return true }
func requestLocalScreenCapturePermission() bool { return true }
func openLocalScreenRecordingSettings()         {}
func resetLocalScreenRecordingPermission()      {}

func captureLocalSourceJPEG(sourceID string, quality int, maxWidth int) ([]byte, error) {
	if strings.HasPrefix(sourceID, "window:") {
		hwndVal, _ := strconv.ParseUint(strings.TrimPrefix(sourceID, "window:"), 10, 64)
		hwnd := uintptr(hwndVal)
		var rc demoWinRect
		r, _, _ := pDemoGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
		if r != 0 && rc.Right > rc.Left && rc.Bottom > rc.Top {
			return captureWinRectOrWindow(hwnd, int(rc.Right-rc.Left), int(rc.Bottom-rc.Top), quality, maxWidth)
		}
	}
	w, _, _ := pDemoGetSystemMetrics.Call(0)
	h, _, _ := pDemoGetSystemMetrics.Call(1)
	if w == 0 || h == 0 {
		return nil, fmt.Errorf("screen dimensions unavailable")
	}
	return captureWinRectOrWindow(0, int(w), int(h), quality, maxWidth)
}

func captureWinRectOrWindow(hwnd uintptr, sw, sh, quality, maxWidth int) ([]byte, error) {
	if sw <= 0 || sh <= 0 {
		return nil, fmt.Errorf("invalid capture dimensions %dx%d", sw, sh)
	}
	hdcScreen, _, _ := pDemoGetDC.Call(0)
	if hdcScreen == 0 {
		return nil, fmt.Errorf("GetDC failed")
	}
	defer pDemoReleaseDC.Call(0, hdcScreen)

	hdcMem, _, _ := pDemoCreateCompatDC.Call(hdcScreen)
	if hdcMem == 0 {
		return nil, fmt.Errorf("CreateCompatibleDC failed")
	}
	defer pDemoDeleteDC.Call(hdcMem)

	bmi := demoBitmapInfoHeader{
		BiSize:        uint32(unsafe.Sizeof(demoBitmapInfoHeader{})),
		BiWidth:       int32(sw),
		BiHeight:      -int32(sh), // top-down
		BiPlanes:      1,
		BiBitCount:    32,
		BiCompression: 0, // BI_RGB
	}
	var bitsPtr unsafe.Pointer
	hbmp, _, _ := pDemoCreateDIBSection.Call(
		hdcScreen,
		uintptr(unsafe.Pointer(&bmi)),
		0, // DIB_RGB_COLORS
		uintptr(unsafe.Pointer(&bitsPtr)),
		0, 0,
	)
	if hbmp == 0 || bitsPtr == nil {
		return nil, fmt.Errorf("CreateDIBSection failed (%dx%d)", sw, sh)
	}
	defer pDemoDeleteObject.Call(hbmp)

	old, _, _ := pDemoSelectObject.Call(hdcMem, hbmp)
	if hwnd != 0 {
		ok, _, _ := pDemoPrintWindow.Call(hwnd, hdcMem, 2) // PW_RENDERFULLCONTENT
		if ok == 0 {
			hdcWin, _, _ := pDemoGetWindowDC.Call(hwnd)
			if hdcWin != 0 {
				pDemoBitBlt.Call(hdcMem, 0, 0, uintptr(sw), uintptr(sh), hdcWin, 0, 0, 0x00CC0020)
				pDemoReleaseDC.Call(hwnd, hdcWin)
			}
		}
	} else {
		pDemoBitBlt.Call(hdcMem, 0, 0, uintptr(sw), uintptr(sh), hdcScreen, 0, 0, 0x00CC0020|0x40000000)
	}
	pDemoGdiFlush.Call()
	pDemoSelectObject.Call(hdcMem, old)

	pix := unsafe.Slice((*byte)(bitsPtr), sw*sh*4)

	dw, dh := sw, sh
	if maxWidth > 0 && sw > maxWidth {
		dw = maxWidth
		dh = (sh * maxWidth) / sw
		if dh < 1 {
			dh = 1
		}
	}
	img := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < dh; y++ {
		sy := (y * sh) / dh
		rowOff := sy * sw * 4
		dstRow := y * img.Stride
		for x := 0; x < dw; x++ {
			sx := (x * sw) / dw
			si := rowOff + sx*4
			di := dstRow + x*4
			img.Pix[di+0] = pix[si+2]
			img.Pix[di+1] = pix[si+1]
			img.Pix[di+2] = pix[si+0]
			img.Pix[di+3] = 255
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
