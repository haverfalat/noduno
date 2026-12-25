//go:build windows

package media

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"noduno/pkg/media/codec"
)

var (
	demoWinU32 = syscall.NewLazyDLL("user32.dll")
	demoWinG32 = syscall.NewLazyDLL("gdi32.dll")

	pDemoGetDC            = demoWinU32.NewProc("GetDC")
	pDemoGetWindowDC      = demoWinU32.NewProc("GetWindowDC")
	pDemoReleaseDC        = demoWinU32.NewProc("ReleaseDC")
	pDemoGetSystemMetrics = demoWinU32.NewProc("GetSystemMetrics")
	pDemoEnumDisplayMons  = demoWinU32.NewProc("EnumDisplayMonitors")
	pDemoGetMonitorInfoW  = demoWinU32.NewProc("GetMonitorInfoW")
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
	pDemoSetStretchMode   = demoWinG32.NewProc("SetStretchBltMode")
	pDemoStretchBlt       = demoWinG32.NewProc("StretchBlt")
	pDemoBitBlt           = demoWinG32.NewProc("BitBlt")
	pDemoGdiFlush         = demoWinG32.NewProc("GdiFlush")
)

type demoWinRect struct{ Left, Top, Right, Bottom int32 }

type demoMonitorInfo struct {
	CbSize    uint32
	RcMonitor demoWinRect
	RcWork    demoWinRect
	DwFlags   uint32
}

type localWinMonitor struct {
	Rect    demoWinRect
	Primary bool
}

var demoMonitorEnumCB = syscall.NewCallback(func(hMon uintptr, _ uintptr, _ *demoWinRect, out *[]localWinMonitor) uintptr {
	var mi demoMonitorInfo
	mi.CbSize = uint32(unsafe.Sizeof(mi))
	if r, _, _ := pDemoGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi))); r != 0 {
		*out = append(*out, localWinMonitor{
			Rect:    mi.RcMonitor,
			Primary: mi.DwFlags&1 != 0,
		})
	}
	return 1
})

var demoWindowEnumCB = syscall.NewCallback(func(hwnd uintptr, out *[]CastSource) uintptr {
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
	*out = append(*out, CastSource{
		ID:    fmt.Sprintf("window:%d", hwnd),
		Label: "Window: " + title,
	})
	if len(*out) >= 40 {
		return 0
	}
	return 1
})

func enumLocalWinMonitors() []localWinMonitor {
	var mons []localWinMonitor
	pDemoEnumDisplayMons.Call(0, 0, demoMonitorEnumCB, uintptr(unsafe.Pointer(&mons)))
	return mons
}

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

type demoWinCapCache struct {
	mu         sync.Mutex
	hdcMem     uintptr
	hbmp       uintptr
	bitsPtr    unsafe.Pointer
	w, h       int
	scaledBGRA []byte
	jpegBuf    bytes.Buffer
}

var demoWinCap demoWinCapCache

func (c *demoWinCapCache) ensureDIBLocked(hdcScreen uintptr, w, h int) error {
	if c.hdcMem == 0 {
		c.hdcMem, _, _ = pDemoCreateCompatDC.Call(hdcScreen)
		if c.hdcMem == 0 {
			return fmt.Errorf("CreateCompatibleDC failed")
		}
	}
	if c.hbmp != 0 && c.w == w && c.h == h && c.bitsPtr != nil {
		return nil
	}
	if c.hbmp != 0 {
		pDemoDeleteObject.Call(c.hbmp)
		c.hbmp = 0
		c.bitsPtr = nil
	}
	bmi := demoBitmapInfoHeader{
		BiSize:        uint32(unsafe.Sizeof(demoBitmapInfoHeader{})),
		BiWidth:       int32(w),
		BiHeight:      -int32(h),
		BiPlanes:      1,
		BiBitCount:    32,
		BiCompression: 0,
	}
	var bitsPtr unsafe.Pointer
	hbmp, _, _ := pDemoCreateDIBSection.Call(
		hdcScreen,
		uintptr(unsafe.Pointer(&bmi)),
		0,
		uintptr(unsafe.Pointer(&bitsPtr)),
		0, 0,
	)
	if hbmp == 0 || bitsPtr == nil {
		return fmt.Errorf("CreateDIBSection failed (%dx%d)", w, h)
	}
	c.hbmp = hbmp
	c.bitsPtr = bitsPtr
	c.w = w
	c.h = h
	return nil
}

func ListLocalCastSources() []CastSource {
	mons := enumLocalWinMonitors()
	var sources []CastSource
	if len(mons) == 0 {
		w, _, _ := pDemoGetSystemMetrics.Call(0)
		h, _, _ := pDemoGetSystemMetrics.Call(1)
		sources = append(sources, CastSource{ID: "display:0", Label: fmt.Sprintf("Primary Display (%dx%d)", w, h)})
	} else {
		for idx, m := range mons {
			w := m.Rect.Right - m.Rect.Left
			h := m.Rect.Bottom - m.Rect.Top
			tag := ""
			if m.Primary {
				tag = " (Primary)"
			}
			sources = append(sources, CastSource{
				ID:    fmt.Sprintf("display:%d", idx),
				Label: fmt.Sprintf("Display %d%s (%dx%d)", idx+1, tag, w, h),
			})
		}
		if len(mons) > 1 {
			vw, _, _ := pDemoGetSystemMetrics.Call(78)
			vh, _, _ := pDemoGetSystemMetrics.Call(79)
			sources = append(sources, CastSource{
				ID:    "display:all",
				Label: fmt.Sprintf("All Displays (%dx%d)", vw, vh),
			})
		}
	}
	pDemoEnumWindows.Call(demoWindowEnumCB, uintptr(unsafe.Pointer(&sources)))
	return sources
}

func HasLocalScreenCapturePermission() bool     { return true }
func RequestLocalScreenCapturePermission() bool { return true }
func OpenLocalScreenRecordingSettings()         {}
func ResetLocalScreenRecordingPermission()      {}

func CaptureLocalSourceJPEG(sourceID string, quality int, maxWidth int) ([]byte, error) {
	if strings.HasPrefix(sourceID, "window:") {
		hwndVal, _ := strconv.ParseUint(strings.TrimPrefix(sourceID, "window:"), 10, 64)
		hwnd := uintptr(hwndVal)
		var rc demoWinRect
		r, _, _ := pDemoGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
		if r != 0 && rc.Right > rc.Left && rc.Bottom > rc.Top {
			return captureWinRectOrWindow(hwnd, 0, 0, int(rc.Right-rc.Left), int(rc.Bottom-rc.Top), quality, maxWidth)
		}
	}
	if sourceID == "display:all" {
		vx, _, _ := pDemoGetSystemMetrics.Call(76)
		vy, _, _ := pDemoGetSystemMetrics.Call(77)
		vw, _, _ := pDemoGetSystemMetrics.Call(78)
		vh, _, _ := pDemoGetSystemMetrics.Call(79)
		if vw > 0 && vh > 0 {
			return captureWinRectOrWindow(0, int(int32(vx)), int(int32(vy)), int(vw), int(vh), quality, maxWidth)
		}
	}
	if strings.HasPrefix(sourceID, "display:") {
		if idx, err := strconv.Atoi(strings.TrimPrefix(sourceID, "display:")); err == nil {
			mons := enumLocalWinMonitors()
			if idx >= 0 && idx < len(mons) {
				r := mons[idx].Rect
				return captureWinRectOrWindow(0, int(r.Left), int(r.Top), int(r.Right-r.Left), int(r.Bottom-r.Top), quality, maxWidth)
			}
		}
	}
	w, _, _ := pDemoGetSystemMetrics.Call(0)
	h, _, _ := pDemoGetSystemMetrics.Call(1)
	if w == 0 || h == 0 {
		return nil, fmt.Errorf("screen dimensions unavailable")
	}
	return captureWinRectOrWindow(0, 0, 0, int(w), int(h), quality, maxWidth)
}

func captureWinRectOrWindow(hwnd uintptr, srcX, srcY, sw, sh, quality, maxWidth int) ([]byte, error) {
	if sw <= 0 || sh <= 0 {
		return nil, fmt.Errorf("invalid capture dimensions %dx%d", sw, sh)
	}
	dw, dh := sw, sh
	if maxWidth > 0 && sw > maxWidth {
		dw = maxWidth
		dh = max(1, (sh*maxWidth)/sw)
	}
	dibW, dibH := dw, dh
	if hwnd != 0 {
		dibW, dibH = sw, sh
	}

	hdcScreen, _, _ := pDemoGetDC.Call(0)
	if hdcScreen == 0 {
		return nil, fmt.Errorf("GetDC failed")
	}
	defer pDemoReleaseDC.Call(0, hdcScreen)

	demoWinCap.mu.Lock()
	defer demoWinCap.mu.Unlock()

	if err := demoWinCap.ensureDIBLocked(hdcScreen, dibW, dibH); err != nil {
		return nil, err
	}

	old, _, _ := pDemoSelectObject.Call(demoWinCap.hdcMem, demoWinCap.hbmp)
	if hwnd != 0 {
		ok, _, _ := pDemoPrintWindow.Call(hwnd, demoWinCap.hdcMem, 2)
		if ok == 0 {
			hdcWin, _, _ := pDemoGetWindowDC.Call(hwnd)
			if hdcWin != 0 {
				pDemoBitBlt.Call(demoWinCap.hdcMem, 0, 0, uintptr(sw), uintptr(sh), hdcWin, 0, 0, 0x00CC0020)
				pDemoReleaseDC.Call(hwnd, hdcWin)
			}
		}
	} else if dw == sw && dh == sh {
		pDemoBitBlt.Call(demoWinCap.hdcMem, 0, 0, uintptr(sw), uintptr(sh), hdcScreen, uintptr(int32(srcX)), uintptr(int32(srcY)), 0x00CC0020|0x40000000)
	} else {
		pDemoSetStretchMode.Call(demoWinCap.hdcMem, 4)
		pDemoStretchBlt.Call(demoWinCap.hdcMem, 0, 0, uintptr(dw), uintptr(dh), hdcScreen, uintptr(int32(srcX)), uintptr(int32(srcY)), uintptr(sw), uintptr(sh), 0x00CC0020|0x40000000)
	}
	pDemoGdiFlush.Call()
	pDemoSelectObject.Call(demoWinCap.hdcMem, old)

	bgra := unsafe.Slice((*byte)(demoWinCap.bitsPtr), dibW*dibH*4)
	if dibW != dw || dibH != dh {
		need := dw * dh * 4
		if cap(demoWinCap.scaledBGRA) < need {
			demoWinCap.scaledBGRA = make([]byte, need)
		}
		dst := demoWinCap.scaledBGRA[:need]
		stepX := (dibW << 16) / dw
		stepY := (dibH << 16) / dh
		for y := 0; y < dh; y++ {
			sy := (y * stepY) >> 16
			sRow := bgra[sy*dibW*4 : (sy+1)*dibW*4]
			dRow := dst[y*dw*4 : (y+1)*dw*4]
			fx := 0
			for di := 0; di < dw*4; di += 4 {
				si := (fx >> 16) * 4
				binary.LittleEndian.PutUint32(dRow[di:], binary.LittleEndian.Uint32(sRow[si:]))
				fx += stepX
			}
		}
		bgra = dst
	}

	demoWinCap.jpegBuf.Reset()
	if err := codec.EncodeBGRAJPEG(&demoWinCap.jpegBuf, bgra, dw*4, dw, dh, quality); err != nil {
		return nil, err
	}
	return append([]byte(nil), demoWinCap.jpegBuf.Bytes()...), nil
}
