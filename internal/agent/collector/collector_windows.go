//go:build windows

package collector

import (
	"fmt"
	"noduno/internal/agent/ipc"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	colU32                 = syscall.NewLazyDLL("user32.dll")
	colK32                 = syscall.NewLazyDLL("kernel32.dll")
	pGetForegroundWindow   = colU32.NewProc("GetForegroundWindow")
	pGetWindowTextW        = colU32.NewProc("GetWindowTextW")
	pGetWindowThreadProcID = colU32.NewProc("GetWindowThreadProcessId")
	pIsWindowVisible       = colU32.NewProc("IsWindowVisible")
	pEnumWindows           = colU32.NewProc("EnumWindows")
	pQueryFullProcImageW   = colK32.NewProc("QueryFullProcessImageNameW")

	winActiveMu       sync.Mutex
	winActiveApp      string
	winActiveTitle    string
	winActiveCachedAt time.Time
)

func GetActiveWindowTitle() (appName, title string) {
	winActiveMu.Lock()
	if time.Since(winActiveCachedAt) < 1500*time.Millisecond {
		a, t := winActiveApp, winActiveTitle
		winActiveMu.Unlock()
		return a, t
	}
	winActiveMu.Unlock()

	resp, err := ipc.Call(ipc.Request{Op: "window.active"}, 2*time.Second)
	if err == nil && resp.OK && resp.Output != "" {
		if parts := strings.SplitN(resp.Output, "\x00", 2); len(parts) == 2 {
			appName, title = parts[0], parts[1]
		} else {
			appName, title = "", resp.Output
		}
	} else {
		appName, title = ReadLocalForegroundWindow()
	}
	winActiveMu.Lock()
	winActiveApp, winActiveTitle, winActiveCachedAt = appName, title, time.Now()
	winActiveMu.Unlock()
	return appName, title
}

func SnapshotOpenWindows() map[string]string {
	resp, err := ipc.Call(ipc.Request{Op: "window.list"}, 2*time.Second)
	if err == nil && resp.OK && resp.Output != "" {
		out := map[string]string{}
		for _, line := range strings.Split(resp.Output, "\n") {
			if parts := strings.SplitN(line, "\x00", 2); len(parts) == 2 && parts[1] != "" {
				out[parts[0]] = parts[1]
			}
		}
		return out
	}
	return nil
}

func ReadLocalForegroundWindow() (string, string) {
	hwnd, _, _ := pGetForegroundWindow.Call()
	if hwnd == 0 {
		return "", ""
	}
	buf := make([]uint16, 256)
	n, _, _ := pGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	title := ""
	if n > 0 {
		title = syscall.UTF16ToString(buf[:n])
	}
	var pid uint32
	pGetWindowThreadProcID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	app := ""
	if pid != 0 {
		app = processNameByPID(pid)
	}
	return app, title
}

func ReadLocalOpenWindows() string {
	var lines []string
	cb := syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		vis, _, _ := pIsWindowVisible.Call(hwnd)
		if vis == 0 {
			return 1
		}
		buf := make([]uint16, 256)
		n, _, _ := pGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if n == 0 {
			return 1
		}
		title := strings.TrimSpace(syscall.UTF16ToString(buf[:n]))
		if title == "" {
			return 1
		}
		var pid uint32
		pGetWindowThreadProcID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		app := processNameByPID(pid)
		lines = append(lines, fmt.Sprintf("%d:%s\x00%s (%s)", hwnd, app, title, app))
		if len(lines) >= 60 {
			return 0
		}
		return 1
	})
	pEnumWindows.Call(cb, 0)
	return strings.Join(lines, "\n")
}

func processNameByPID(pid uint32) string {
	h, err := syscall.OpenProcess(0x1000, false, pid)
	if err != nil {
		return fmt.Sprintf("pid:%d", pid)
	}
	defer syscall.CloseHandle(h)
	var exe [260]uint16
	size := uint32(len(exe))
	r, _, _ := pQueryFullProcImageW.Call(uintptr(h), 0, uintptr(unsafe.Pointer(&exe[0])), uintptr(unsafe.Pointer(&size)))
	if r == 0 || size == 0 {
		return fmt.Sprintf("pid:%d", pid)
	}
	return filepath.Base(syscall.UTF16ToString(exe[:size]))
}
