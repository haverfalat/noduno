//go:build windows

package screen

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"noduno/internal/agent/ipc"
	"noduno/pkg/protocol"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procThreadDPI           = user32.NewProc("SetThreadDpiAwarenessContext")
	procEnumDisplayMonitors = user32.NewProc("EnumDisplayMonitors")
	procGetMonitorInfoW     = user32.NewProc("GetMonitorInfoW")
	procGetDC               = user32.NewProc("GetDC")
	procReleaseDC           = user32.NewProc("ReleaseDC")
	procSendInput           = user32.NewProc("SendInput")
	procGetSystemMetrics    = user32.NewProc("GetSystemMetrics")
	procOpenClipboard       = user32.NewProc("OpenClipboard")
	procCloseClipboard      = user32.NewProc("CloseClipboard")
	procEmptyClipboard      = user32.NewProc("EmptyClipboard")
	procGetClipboardData    = user32.NewProc("GetClipboardData")
	procSetClipboardData    = user32.NewProc("SetClipboardData")

	procCreateCompatibleDC     = gdi32.NewProc("CreateCompatibleDC")
	procDeleteDC               = gdi32.NewProc("DeleteDC")
	procCreateCompatibleBitmap = gdi32.NewProc("CreateCompatibleBitmap")
	procSelectObject           = gdi32.NewProc("SelectObject")
	procDeleteObject           = gdi32.NewProc("DeleteObject")
	procStretchMode            = gdi32.NewProc("SetStretchBltMode")
	procStretchBlt             = gdi32.NewProc("StretchBlt")
	procBitBlt                 = gdi32.NewProc("BitBlt")
	procGetDIBits              = gdi32.NewProc("GetDIBits")

	procGlobalAlloc  = kernel32.NewProc("GlobalAlloc")
	procGlobalLock   = kernel32.NewProc("GlobalLock")
	procGlobalUnlock = kernel32.NewProc("GlobalUnlock")
)

type winRect struct{ Left, Top, Right, Bottom int32 }
type monitorInfoEx struct {
	Size    uint32
	Monitor winRect
	Work    winRect
	Flags   uint32
	Device  [32]uint16
}
type bitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

type winDisplayRect struct {
	id      int
	name    string
	rect    winRect
	primary bool
}

var monitorCallback = syscall.NewCallback(func(hmon, hdc uintptr, rect *winRect, out *[]winDisplayRect) uintptr {
	list := *out
	var info monitorInfoEx
	info.Size = uint32(unsafe.Sizeof(info))
	if r, _, _ := procGetMonitorInfoW.Call(hmon, uintptr(unsafe.Pointer(&info))); r != 0 {
		name := windows.UTF16ToString(info.Device[:])
		if name == "" {
			name = fmt.Sprintf("Display %d", len(list)+1)
		}
		list = append(list, winDisplayRect{
			id:      len(list) + 1,
			name:    name,
			rect:    info.Monitor,
			primary: info.Flags&1 != 0,
		})
	}
	*out = list
	return 1
})

func enumWinDisplays() []winDisplayRect {
	var list []winDisplayRect
	procEnumDisplayMonitors.Call(0, 0, monitorCallback, uintptr(unsafe.Pointer(&list)))
	return list
}

var (
	winCapMu   sync.Mutex
	winCapBufs [2]*image.RGBA
	winCapSlot int
)

func nextWinCapRGBA(w, h int) *image.RGBA {
	winCapMu.Lock()
	defer winCapMu.Unlock()
	winCapSlot ^= 1
	img := winCapBufs[winCapSlot]
	if img == nil || img.Rect.Dx() != w || img.Rect.Dy() != h {
		img = image.NewRGBA(image.Rect(0, 0, w, h))
		winCapBufs[winCapSlot] = img
	}
	return img
}

func screenInputTrusted() bool { return true }

func ListDisplays() []protocol.Display {
	if ipc.IsSession0() {
		if resp, err := ipc.Call(ipc.Request{Op: "displays"}, 5*time.Second); err == nil {
			return resp.Displays
		}
		return nil
	}
	return ListDisplaysDirect()
}

func ListDisplaysDirect() []protocol.Display {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if procThreadDPI.Find() == nil {
		if old, _, _ := procThreadDPI.Call(^uintptr(3)); old != 0 {
			defer procThreadDPI.Call(old)
		}
	}
	raw := enumWinDisplays()
	out := make([]protocol.Display, 0, len(raw))
	for _, d := range raw {
		out = append(out, protocol.Display{
			ID:   d.id,
			Name: d.name,
			X:    int(d.rect.Left), Y: int(d.rect.Top), Connected: true,
			Width:   int(d.rect.Right - d.rect.Left),
			Height:  int(d.rect.Bottom - d.rect.Top),
			Primary: d.primary,
		})
	}
	return out
}

func winDisplayByID(id int) (winDisplayRect, bool) {
	raw := enumWinDisplays()
	for _, d := range raw {
		if d.id == id || (id == 0 && d.primary) {
			return d, true
		}
	}
	if id == 0 && len(raw) > 0 {
		return raw[0], true
	}
	return winDisplayRect{}, false
}

func captureDisplayFast(displayID int, scale float64, quality int, format string, lastHash uint64, patch, tiles bool) (ipc.Response, bool, error) {
	if !ipc.IsSession0() {
		return ipc.Response{}, false, nil
	}
	resp, err := ipc.Call(ipc.Request{Op: "capture", Display: displayID, Scale: scale, Quality: quality, Format: format, LastHash: lastHash, BinaryMedia: true, AllowPatch: patch, Tiles: tiles}, 5*time.Second)
	return resp, true, err
}

func CaptureDisplay(displayID int, scale float64) (image.Image, error) {
	if ipc.IsSession0() {
		resp, err := ipc.Call(ipc.Request{Op: "capture", BinaryMedia: true, Display: displayID, Scale: scale, Quality: 80}, 8*time.Second)
		if err != nil {
			return nil, err
		}
		return jpeg.Decode(bytes.NewReader(resp.JPEG))
	}
	return CaptureDisplayDirect(displayID, scale)
}

func CaptureDisplayDirect(displayID int, scale float64) (image.Image, error) {
	if !!ipc.IsSession0() {
		return nil, fmt.Errorf("Windows desktop capture requires an interactive user session. The service runs in Session 0")
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if procThreadDPI.Find() == nil {
		if old, _, _ := procThreadDPI.Call(^uintptr(3)); old != 0 {
			defer procThreadDPI.Call(old)
		}
	}
	d, ok := winDisplayByID(displayID)
	if !ok {
		return nil, fmt.Errorf("no display available")
	}
	srcW := int(d.rect.Right - d.rect.Left)
	srcH := int(d.rect.Bottom - d.rect.Top)
	if srcW <= 0 || srcH <= 0 {
		return nil, fmt.Errorf("invalid display bounds")
	}

	if dxgiImg, err := captureDXGI(d.rect, scale); err == nil && dxgiImg != nil {
		return dxgiImg, nil
	}

	hdcScreen, _, _ := procGetDC.Call(0)
	if hdcScreen == 0 {
		return nil, fmt.Errorf("GetDC failed")
	}
	defer procReleaseDC.Call(0, hdcScreen)

	hdcMem, _, _ := procCreateCompatibleDC.Call(hdcScreen)
	if hdcMem == 0 {
		return nil, fmt.Errorf("CreateCompatibleDC failed")
	}
	defer procDeleteDC.Call(hdcMem)

	hbm, _, _ := procCreateCompatibleBitmap.Call(hdcScreen, uintptr(srcW), uintptr(srcH))
	if hbm == 0 {
		return nil, fmt.Errorf("CreateCompatibleBitmap failed")
	}
	defer procDeleteObject.Call(hbm)

	old, _, _ := procSelectObject.Call(hdcMem, hbm)
	if old == 0 {
		return nil, fmt.Errorf("SelectObject failed")
	}

	const srccopy = 0x00CC0020
	copied, _, _ := procBitBlt.Call(hdcMem, 0, 0, uintptr(srcW), uintptr(srcH), hdcScreen, uintptr(d.rect.Left), uintptr(d.rect.Top), srccopy)
	if r, _, _ := procSelectObject.Call(hdcMem, old); r == 0 {
		return nil, fmt.Errorf("cannot deselect capture bitmap")
	}
	if copied == 0 {
		return nil, fmt.Errorf("BitBlt failed")
	}

	var bi bitmapInfoHeader
	bi.Size = uint32(unsafe.Sizeof(bi))
	bi.Width = int32(srcW)
	bi.Height = -int32(srcH)
	bi.Planes = 1
	bi.BitCount = 32

	rawBGRA := make([]byte, srcW*srcH*4)
	if rows, _, _ := procGetDIBits.Call(hdcScreen, hbm, 0, uintptr(srcH), uintptr(unsafe.Pointer(&rawBGRA[0])), uintptr(unsafe.Pointer(&bi)), 0); rows != uintptr(srcH) {
		return nil, fmt.Errorf("GetDIBits returned %d of %d rows", rows, srcH)
	}
	dstW, dstH := max(1, int(float64(srcW)*scale)), max(1, int(float64(srcH)*scale))
	return scaleBGRAToRGBA(rawBGRA, srcW*4, srcW, srcH, dstW, dstH), nil
}
