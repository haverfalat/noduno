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
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
	"noduno/internal/configuration"
	"noduno/internal/protocol"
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

// NewCallback slots are permanent. Pass a per-call slice through LPARAM
// so concurrent synchronous enumerations can share one callback.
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

func listDisplays() []protocol.Display {
	if isSession0() {
		if resp, err := sessionHelperCall(ipcRequest{Op: "displays"}, 5*time.Second); err == nil {
			return resp.Displays
		}
		return nil
	}
	return listDisplaysDirect()
}

func listDisplaysDirect() []protocol.Display {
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

// captureDisplayFast avoids double JPEG encode/decode when running in Windows Session 0:
// the interactive helper hashes & encodes the frame once and returns raw JPEG/PNG bytes directly.
func captureDisplayFast(displayID int, scale float64, quality int, format string, lastHash uint64, patch, tiles bool) (ipcResponse, bool, error) {
	if !isSession0() {
		return ipcResponse{}, false, nil
	}
	resp, err := sessionHelperCall(ipcRequest{Op: "capture", Display: displayID, Scale: scale, Quality: quality, Format: format, LastHash: lastHash, BinaryMedia: true, AllowPatch: patch, Tiles: tiles}, 5*time.Second)
	return resp, true, err
}

func captureDisplay(displayID int, scale float64) (image.Image, error) {
	if isSession0() {
		resp, err := sessionHelperCall(ipcRequest{Op: "capture", BinaryMedia: true, Display: displayID, Scale: scale, Quality: 80}, 8*time.Second)
		if err != nil {
			return nil, err
		}
		return jpeg.Decode(bytes.NewReader(resp.JPEG))
	}
	return captureDisplayDirect(displayID, scale)
}

func captureDisplayDirect(displayID int, scale float64) (image.Image, error) {
	if !interactiveWindowsSession() {
		return nil, fmt.Errorf("Windows desktop capture requires an interactive user session. The service runs in Session 0")
	}
	// Use physical monitor coordinates for capture, even when the host uses
	// 125% or 150% scaling. Restore the calling thread before returning it to Go.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if procThreadDPI.Find() == nil {
		if old, _, _ := procThreadDPI.Call(^uintptr(3)); old != 0 {
			defer procThreadDPI.Call(old)
		} // PER_MONITOR_AWARE_V2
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

	// Fast Path 1: GPU DXGI Desktop Duplication (<2ms capture, 60+ FPS, zero GDI DWM stall).
	if dxgiImg, err := captureDXGI(d.rect, scale); err == nil && dxgiImg != nil {
		return dxgiImg, nil
	}

	// Fast Path 2 (GDI fallback for RDP / secure desktop): NEVER call StretchBlt directly on
	// GetDC(0) (which stalls 35-50ms reading VRAM across PCIe). Always BitBlt 1:1 first,
	// then downscale in cached RAM via scaleBGRAToRGBA.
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
	bi.Height = -int32(srcH) // top-down
	bi.Planes = 1
	bi.BitCount = 32

	rawBGRA := make([]byte, srcW*srcH*4)
	if rows, _, _ := procGetDIBits.Call(hdcScreen, hbm, 0, uintptr(srcH), uintptr(unsafe.Pointer(&rawBGRA[0])), uintptr(unsafe.Pointer(&bi)), 0); rows != uintptr(srcH) {
		return nil, fmt.Errorf("GetDIBits returned %d of %d rows", rows, srcH)
	}
	dstW, dstH := max(1, int(float64(srcW)*scale)), max(1, int(float64(srcH)*scale))
	return scaleBGRAToRGBA(rawBGRA, srcW*4, srcW, srcH, dstW, dstH), nil
}

type mouseInput struct {
	Type uint32
	_    uint32
	DX   int32
	DY   int32
	Data uint32
	Flag uint32
	Time uint32
	_    uint32
	Info uintptr
}

func screenMouse(displayID int, action string, nx, ny float64, button string) {
	if isSession0() {
		_, _ = sessionHelperCall(ipcRequest{
			Op:          "input",
			ScreenFrame: &protocol.ScreenFrame{Kind: "mouse", Display: displayID, Action: action, X: nx, Y: ny, Button: button},
		}, 2*time.Second)
		return
	}
	screenMouseDirect(displayID, action, nx, ny, button)
}

func screenMouseDirect(displayID int, action string, nx, ny float64, button string) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if procThreadDPI.Find() == nil {
		if old, _, _ := procThreadDPI.Call(^uintptr(3)); old != 0 {
			defer procThreadDPI.Call(old)
		}
	}
	d, ok := winDisplayByID(displayID)
	if !ok {
		return
	}
	if nx < 0 {
		nx = 0
	} else if nx > 1 {
		nx = 1
	}
	if ny < 0 {
		ny = 0
	} else if ny > 1 {
		ny = 1
	}
	vx, _, _ := procGetSystemMetrics.Call(76) // SM_XVIRTUALSCREEN
	vy, _, _ := procGetSystemMetrics.Call(77) // SM_YVIRTUALSCREEN
	vw, _, _ := procGetSystemMetrics.Call(78) // SM_CXVIRTUALSCREEN
	vh, _, _ := procGetSystemMetrics.Call(79) // SM_CYVIRTUALSCREEN
	if vw == 0 || vh == 0 {
		return
	}
	px := float64(d.rect.Left) + nx*float64(d.rect.Right-d.rect.Left)
	py := float64(d.rect.Top) + ny*float64(d.rect.Bottom-d.rect.Top)
	absX := int32((px - float64(int32(vx))) * 65535.0 / float64(int32(vw)))
	absY := int32((py - float64(int32(vy))) * 65535.0 / float64(int32(vh)))

	const (
		moveFlag   = 0x0001 | 0x8000 | 0x4000 // MOVE | ABSOLUTE | VIRTUALDESK
		leftDown   = 0x0002
		leftUp     = 0x0004
		rightDown  = 0x0008
		rightUp    = 0x0010
		middleDown = 0x0020
		middleUp   = 0x0040
	)
	downFlag, upFlag := uint32(leftDown), uint32(leftUp)
	if button == "right" {
		downFlag, upFlag = rightDown, rightUp
	} else if button == "middle" {
		downFlag, upFlag = middleDown, middleUp
	}
	send := func(flags uint32) {
		in := mouseInput{Type: 0, DX: absX, DY: absY, Flag: flags | moveFlag}
		procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
	}
	switch action {
	case "move":
		send(0)
	case "down":
		send(downFlag)
	case "up":
		send(upFlag)
	case "click":
		send(downFlag)
		send(upFlag)
	case "dblclick":
		send(downFlag)
		send(upFlag)
		send(downFlag)
		send(upFlag)
	}
}

func screenScroll(displayID int, x, y, dx, dy float64) {
	if isSession0() {
		_, _ = sessionHelperCall(ipcRequest{
			Op:          "input",
			ScreenFrame: &protocol.ScreenFrame{Kind: "scroll", Display: displayID, X: x, Y: y, DeltaX: dx, DeltaY: dy},
		}, 2*time.Second)
		return
	}
	screenScrollDirect(displayID, x, y, dx, dy)
}

func screenScrollDirect(_ int, _, _, _, dy float64) {
	in := mouseInput{Type: 0, Data: uint32(int32(dy * 120)), Flag: 0x0800}
	procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
}

type keybdInput struct {
	Type uint32
	_    uint32
	VK   uint16
	Scan uint16
	Flag uint32
	Time uint32
	Info uintptr
	_    [8]byte
}

func screenKey(action, key, text string, mods []string) {
	if isSession0() {
		_, _ = sessionHelperCall(ipcRequest{
			Op:          "input",
			ScreenFrame: &protocol.ScreenFrame{Kind: "key", Action: action, Key: key, Text: text, Modifiers: mods},
		}, 2*time.Second)
		return
	}
	screenKeyDirect(action, key, text, mods)
}

func winModifierVK(m string) uint16 {
	switch strings.ToLower(m) {
	case "shift":
		return 0xA0 // VK_LSHIFT
	case "ctrl", "control":
		return 0xA2 // VK_LCONTROL
	case "alt", "option":
		return 0xA4 // VK_LMENU
	case "super", "win", "cmd", "meta":
		return 0x5B // VK_LWIN
	}
	return 0
}

func winIsExtendedVK(vk uint16) bool {
	switch vk {
	case 0x5B, 0x5C, 0xA3, 0xA5, 0x2D, 0x2E, 0x24, 0x23, 0x21, 0x22, 0x25, 0x26, 0x27, 0x28:
		return true
	}
	return false
}

func winLookupVK(key string) uint16 {
	vkMap := map[string]uint16{
		"Return": 0x0D, "Enter": 0x0D, "Tab": 0x09, "Space": 0x20, "BackSpace": 0x08,
		"Escape": 0x1B, "Delete": 0x2E, "Insert": 0x2D, "Home": 0x24, "End": 0x23,
		"PageUp": 0x21, "Prior": 0x21, "PageDown": 0x22, "Next": 0x22,
		"Left": 0x25, "Up": 0x26, "Right": 0x27, "Down": 0x28,
		"CapsLock": 0x14, "PrintScreen": 0x2C,
		"LeftShift": 0xA0, "RightShift": 0xA1, "Shift_L": 0xA0, "Shift_R": 0xA1,
		"LeftControl": 0xA2, "RightControl": 0xA3, "Control_L": 0xA2, "Control_R": 0xA3,
		"LeftAlt": 0xA4, "RightAlt": 0xA5, "Alt_L": 0xA4, "Alt_R": 0xA5,
		"LeftSuper": 0x5B, "RightSuper": 0x5C, "Super_L": 0x5B, "Super_R": 0x5C, "Win": 0x5B,
		"F1": 0x70, "F2": 0x71, "F3": 0x72, "F4": 0x73, "F5": 0x74, "F6": 0x75,
		"F7": 0x76, "F8": 0x77, "F9": 0x78, "F10": 0x79, "F11": 0x7A, "F12": 0x7B,
		"-": 0xBD, "=": 0xBB, "[": 0xDB, "]": 0xDD, "\\": 0xDC,
		";": 0xBA, "'": 0xDE, ",": 0xBC, ".": 0xBE, "/": 0xBF, "`": 0xC0,
	}
	if vk := vkMap[key]; vk != 0 {
		return vk
	}
	if len(key) == 1 {
		ch := key[0]
		if ch >= 'a' && ch <= 'z' {
			return uint16(ch - 'a' + 'A')
		}
		if (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') {
			return uint16(ch)
		}
	}
	return 0
}

func sendVKEvent(vk uint16, up bool) {
	var flags uint32
	if winIsExtendedVK(vk) {
		flags |= 0x0001 // KEYEVENTF_EXTENDEDKEY
	}
	if up {
		flags |= 0x0002 // KEYEVENTF_KEYUP
	}
	in := keybdInput{Type: 1, VK: vk, Flag: flags}
	procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
}

func screenKeyDirect(action, key, text string, mods []string) {
	if action == "char" && text != "" {
		for _, u := range utf16.Encode([]rune(text)) {
			ins := [2]keybdInput{
				{Type: 1, Scan: u, Flag: 0x0004},
				{Type: 1, Scan: u, Flag: 0x0004 | 0x0002},
			}
			procSendInput.Call(2, uintptr(unsafe.Pointer(&ins[0])), unsafe.Sizeof(ins[0]))
		}
		return
	}
	vk := winLookupVK(key)
	if vk == 0 {
		return
	}
	switch action {
	case "key_down":
		sendVKEvent(vk, false)
	case "key_up":
		sendVKEvent(vk, true)
	case "key":
		var modVKs []uint16
		for _, m := range mods {
			if mvk := winModifierVK(m); mvk != 0 && mvk != vk {
				modVKs = append(modVKs, mvk)
				sendVKEvent(mvk, false)
			}
		}
		sendVKEvent(vk, false)
		sendVKEvent(vk, true)
		for i := len(modVKs) - 1; i >= 0; i-- {
			sendVKEvent(modVKs[i], true)
		}
	}
}

var (
	procGlobalFree    = kernel32.NewProc("GlobalFree")
	procGlobalSize    = kernel32.NewProc("GlobalSize")
	procMoveMemory    = kernel32.NewProc("RtlMoveMemory")
	procCreateWindow  = user32.NewProc("CreateWindowExW")
	procDestroyWindow = user32.NewProc("DestroyWindow")
)

func getClipboardText() string {
	if isSession0() {
		if resp, err := sessionHelperCall(ipcRequest{Op: "clip.get"}, 5*time.Second); err == nil {
			return resp.ClipText
		}
		return ""
	}
	return getClipboardTextDirect()
}

func getClipboardTextDirect() string {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if r, _, _ := procOpenClipboard.Call(0); r == 0 {
		return ""
	}
	defer procCloseClipboard.Call()
	h, _, _ := procGetClipboardData.Call(13)
	if h == 0 {
		return ""
	}
	size, _, _ := procGlobalSize.Call(h)
	units := min(size/2, uintptr(configuration.MaxClipboardBytes+1))
	if units == 0 {
		return ""
	}
	ptr, _, _ := procGlobalLock.Call(h)
	if ptr == 0 {
		return ""
	}
	defer procGlobalUnlock.Call(h)
	// Bound the copy even if the clipboard producer omitted the terminator.
	buf := make([]uint16, units)
	procMoveMemory.Call(uintptr(unsafe.Pointer(&buf[0])), ptr, units*2)
	return windows.UTF16ToString(buf)
}

func setClipboardText(text string) error {
	if isSession0() {
		_, err := sessionHelperCall(ipcRequest{Op: "clip.set", ClipText: text}, 5*time.Second)
		return err
	}
	return setClipboardTextDirect(text)
}

func setClipboardTextDirect(text string) error {
	u16, err := windows.UTF16FromString(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", "\r\n"))
	if err != nil {
		return err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	// EmptyClipboard requires an owner for subsequent SetClipboardData.
	class, _ := windows.UTF16PtrFromString("STATIC")
	const hwndMessage = ^uintptr(2)
	hwnd, _, err := procCreateWindow.Call(0, uintptr(unsafe.Pointer(class)), 0, 0, 0, 0, 0, 0, hwndMessage, 0, 0, 0)
	if hwnd == 0 {
		return fmt.Errorf("create clipboard owner: %w", err)
	}
	defer procDestroyWindow.Call(hwnd)
	if r, _, err := procOpenClipboard.Call(hwnd); r == 0 {
		return fmt.Errorf("open clipboard: %w", err)
	}
	defer procCloseClipboard.Call()
	size := uintptr(len(u16) * 2)
	h, _, err := procGlobalAlloc.Call(0x0042, size)
	if h == 0 {
		return fmt.Errorf("allocate clipboard: %w", err)
	}
	defer func() {
		if h != 0 {
			procGlobalFree.Call(h)
		}
	}()
	ptr, _, err := procGlobalLock.Call(h)
	if ptr == 0 {
		return fmt.Errorf("lock clipboard: %w", err)
	}
	procMoveMemory.Call(ptr, uintptr(unsafe.Pointer(&u16[0])), size)
	procGlobalUnlock.Call(h)
	if r, _, err := procEmptyClipboard.Call(); r == 0 {
		return fmt.Errorf("empty clipboard: %w", err)
	}
	if r, _, err := procSetClipboardData.Call(13, h); r == 0 {
		return fmt.Errorf("write clipboard: %w", err)
	}
	h = 0 // The system owns the allocation now.
	return nil
}
