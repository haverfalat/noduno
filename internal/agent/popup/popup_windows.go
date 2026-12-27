//go:build windows

package popup

import (
	"os"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"noduno/internal/agent/ipc"
	"noduno/pkg/protocol"
)

var (
	user32                    = windows.NewLazySystemDLL("user32.dll")
	procEnumWindows           = user32.NewProc("EnumWindows")
	procGetWindowThreadProcID = user32.NewProc("GetWindowThreadProcessId")
	procIsWindowVisible       = user32.NewProc("IsWindowVisible")
	procSetWindowPos          = user32.NewProc("SetWindowPos")
	procGetForegroundWindow   = user32.NewProc("GetForegroundWindow")
	procAttachThreadInput     = user32.NewProc("AttachThreadInput")
	procSetForegroundWindow   = user32.NewProc("SetForegroundWindow")
	procBringWindowToTop      = user32.NewProc("BringWindowToTop")
	procAllowSetForeground    = user32.NewProc("AllowSetForegroundWindow")
	kernel32                  = windows.NewLazySystemDLL("kernel32.dll")
	procGetCurrentThreadID    = kernel32.NewProc("GetCurrentThreadId")
)

const (
	hwndTopMost   = ^uintptr(0) // -1
	swpNoSize     = 0x0001
	swpNoMove     = 0x0002
	swpShowWindow = 0x0040
	asfwAny       = ^uintptr(0)
)

func Show(req protocol.PopupRequest) (protocol.PopupResult, error) {
	if ipc.IsSession0() {
		resp, err := ipc.Call(ipc.Request{Op: "popup", Popup: &req}, 3*time.Minute)
		if err != nil {
			return protocol.PopupResult{}, err
		}
		if resp.PopupRes != nil {
			return *resp.PopupRes, nil
		}
		return protocol.PopupResult{}, nil
	}
	return ShowDirect(req)
}

func bringPopupToForeground(done <-chan struct{}) {
	pid := uint32(os.Getpid())
	_, _, _ = procAllowSetForeground.Call(asfwAny)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-done:
			return
		case <-time.After(60 * time.Millisecond):
		}
		var found uintptr
		cb := syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
			vis, _, _ := procIsWindowVisible.Call(hwnd)
			if vis == 0 {
				return 1
			}
			var winPID uint32
			_, _, _ = procGetWindowThreadProcID.Call(hwnd, uintptr(unsafe.Pointer(&winPID)))
			if winPID == pid {
				found = hwnd
				return 0
			}
			return 1
		})
		_, _, _ = procEnumWindows.Call(cb, 0)
		if found != 0 {
			forceForegroundWindow(found)
			return
		}
	}
}

func forceForegroundWindow(hwnd uintptr) {
	_, _, _ = procSetWindowPos.Call(hwnd, hwndTopMost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpShowWindow)
	fg, _, _ := procGetForegroundWindow.Call()
	curTID, _, _ := procGetCurrentThreadID.Call()
	var fgTID uintptr
	if fg != 0 {
		fgTID, _, _ = procGetWindowThreadProcID.Call(fg, 0)
	}
	if fgTID != 0 && fgTID != curTID {
		_, _, _ = procAttachThreadInput.Call(fgTID, curTID, 1)
		defer procAttachThreadInput.Call(fgTID, curTID, 0)
	}
	_, _, _ = procBringWindowToTop.Call(hwnd)
	_, _, _ = procSetForegroundWindow.Call(hwnd)
}
