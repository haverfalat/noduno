//go:build windows

package activity

import (
	"syscall"
	"time"
	"unsafe"
)

type lastInputInfo struct {
	cbSize uint32
	dwTime uint32
}

var (
	idleUser32   = syscall.NewLazyDLL("user32.dll")
	idleKernel32 = syscall.NewLazyDLL("kernel32.dll")
	procLastIn   = idleUser32.NewProc("GetLastInputInfo")
	procTickCnt  = idleKernel32.NewProc("GetTickCount")
)

func idleDuration() time.Duration {
	var lii lastInputInfo
	lii.cbSize = uint32(unsafe.Sizeof(lii))
	r, _, _ := procLastIn.Call(uintptr(unsafe.Pointer(&lii)))
	if r == 0 || lii.dwTime == 0 {
		return 0
	}
	now, _, _ := procTickCnt.Call()
	elapsed := uint32(now) - lii.dwTime
	return time.Duration(elapsed) * time.Millisecond
}
