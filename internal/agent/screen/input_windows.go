//go:build windows

package screen

import (
	"fmt"
	"runtime"
	"strings"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"

	"noduno/internal/agent/ipc"
	"noduno/pkg/core/configuration"
	"noduno/pkg/protocol"
)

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

func screenMouse(displayID int, action string, nx, ny float64, button string) {
	if ipc.IsSession0() {
		_, _ = ipc.Call(ipc.Request{
			Op:          "input",
			ScreenFrame: &protocol.ScreenFrame{Kind: "mouse", Display: displayID, Action: action, X: nx, Y: ny, Button: button},
		}, 2*time.Second)
		return
	}
	ScreenMouseDirect(displayID, action, nx, ny, button)
}

func ScreenMouseDirect(displayID int, action string, nx, ny float64, button string) {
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
	nx = min(1, max(0, nx))
	ny = min(1, max(0, ny))
	vx, _, _ := procGetSystemMetrics.Call(76)
	vy, _, _ := procGetSystemMetrics.Call(77)
	vw, _, _ := procGetSystemMetrics.Call(78)
	vh, _, _ := procGetSystemMetrics.Call(79)
	if vw == 0 || vh == 0 {
		return
	}
	px := float64(d.rect.Left) + nx*float64(d.rect.Right-d.rect.Left)
	py := float64(d.rect.Top) + ny*float64(d.rect.Bottom-d.rect.Top)
	absX := int32((px - float64(int32(vx))) * 65535.0 / float64(int32(vw)))
	absY := int32((py - float64(int32(vy))) * 65535.0 / float64(int32(vh)))

	const (
		moveFlag   = 0x0001 | 0x8000 | 0x4000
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
	if ipc.IsSession0() {
		_, _ = ipc.Call(ipc.Request{
			Op:          "input",
			ScreenFrame: &protocol.ScreenFrame{Kind: "scroll", Display: displayID, X: x, Y: y, DeltaX: dx, DeltaY: dy},
		}, 2*time.Second)
		return
	}
	ScreenScrollDirect(displayID, x, y, dx, dy)
}

func ScreenScrollDirect(_ int, _, _, dx, dy float64) {
	if dy != 0 {
		in := mouseInput{Type: 0, Data: uint32(int32(dy * 120)), Flag: 0x0800}
		procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
	}
	if dx != 0 {
		in := mouseInput{Type: 0, Data: uint32(int32(dx * 120)), Flag: 0x01000}
		procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
	}
}

func isCtrlAltDel(key string, mods []string) bool {
	if !strings.EqualFold(key, "Delete") && !strings.EqualFold(key, "Del") {
		return false
	}
	hasCtrl, hasAlt := false, false
	for _, m := range mods {
		switch strings.ToLower(m) {
		case "ctrl", "control":
			hasCtrl = true
		case "alt", "option":
			hasAlt = true
		}
	}
	return hasCtrl && hasAlt
}

func screenKey(action, key, text string, mods []string) {
	if isCtrlAltDel(key, mods) {
		// SendSAS(FALSE) must run from the Session 0 SYSTEM service so it works on Winlogon / Windows Server.
		_ = ipc.SendWindowsSAS()
		return
	}
	if ipc.IsSession0() {
		_, _ = ipc.Call(ipc.Request{
			Op:          "input",
			ScreenFrame: &protocol.ScreenFrame{Kind: "key", Action: action, Key: key, Text: text, Modifiers: mods},
		}, 2*time.Second)
		return
	}
	ScreenKeyDirect(action, key, text, mods)
}

func winModifierVK(m string) uint16 {
	switch strings.ToLower(m) {
	case "shift":
		return 0xA0
	case "ctrl", "control":
		return 0xA2
	case "alt", "option":
		return 0xA4
	case "super", "win", "cmd", "meta":
		return 0x5B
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
		flags |= 0x0001
	}
	if up {
		flags |= 0x0002
	}
	in := keybdInput{Type: 1, VK: vk, Flag: flags}
	procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
}

func ScreenKeyDirect(action, key, text string, mods []string) {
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
	procIsClipboardFormatAvailable = user32.NewProc("IsClipboardFormatAvailable")
	procGlobalFree                 = kernel32.NewProc("GlobalFree")
	procGlobalSize                 = kernel32.NewProc("GlobalSize")
	procMoveMemory                 = kernel32.NewProc("RtlMoveMemory")
	procCreateWindow               = user32.NewProc("CreateWindowExW")
	procDestroyWindow              = user32.NewProc("DestroyWindow")
)

func GetClipboardText() string {
	text, _ := ReadClipboardText()
	return text
}

func ReadClipboardText() (string, error) {
	if ipc.IsSession0() {
		resp, err := ipc.Call(ipc.Request{Op: "clip.get"}, 5*time.Second)
		return resp.ClipText, err
	}
	return ReadClipboardTextDirect()
}

func openClipboard(owner uintptr) error {
	for i := 0; ; i++ {
		r, _, err := procOpenClipboard.Call(owner)
		if r != 0 {
			return nil
		}
		if i == 4 {
			return fmt.Errorf("open clipboard: %w", err)
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func ReadClipboardTextDirect() (string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := openClipboard(0); err != nil {
		return "", err
	}
	defer procCloseClipboard.Call()
	if ok, _, _ := procIsClipboardFormatAvailable.Call(13); ok == 0 {
		return "", nil
	}
	h, _, err := procGetClipboardData.Call(13)
	if h == 0 {
		return "", fmt.Errorf("read clipboard: %w", err)
	}
	size, _, err := procGlobalSize.Call(h)
	units := min(size/2, uintptr(configuration.MaxClipboardBytes+1))
	if units == 0 {
		return "", fmt.Errorf("read clipboard size: %w", err)
	}
	ptr, _, err := procGlobalLock.Call(h)
	if ptr == 0 {
		return "", fmt.Errorf("lock clipboard: %w", err)
	}
	defer procGlobalUnlock.Call(h)
	buf := make([]uint16, units)
	procMoveMemory.Call(uintptr(unsafe.Pointer(&buf[0])), ptr, units*2)
	return windows.UTF16ToString(buf), nil
}

func SetClipboardText(text string) error {
	if ipc.IsSession0() {
		_, err := ipc.Call(ipc.Request{Op: "clip.set", ClipText: text}, 5*time.Second)
		return err
	}
	return SetClipboardTextDirect(text)
}

func SetClipboardTextDirect(text string) error {
	u16, err := windows.UTF16FromString(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", "\r\n"))
	if err != nil {
		return err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	class, _ := windows.UTF16PtrFromString("STATIC")
	const hwndMessage = ^uintptr(2)
	hwnd, _, err := procCreateWindow.Call(0, uintptr(unsafe.Pointer(class)), 0, 0, 0, 0, 0, 0, hwndMessage, 0, 0, 0)
	if hwnd == 0 {
		return fmt.Errorf("create clipboard owner: %w", err)
	}
	defer procDestroyWindow.Call(hwnd)
	if err := openClipboard(hwnd); err != nil {
		return err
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
	h = 0
	return nil
}
