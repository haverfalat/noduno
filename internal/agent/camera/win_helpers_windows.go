//go:build windows

package camera

import (
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32            = windows.NewLazySystemDLL("user32.dll")
	procDestroyWindow = user32.NewProc("DestroyWindow")
)

func comVtbl(obj uintptr, index int) uintptr {
	vtbl := *(*uintptr)(unsafe.Pointer(obj))
	return *(*uintptr)(unsafe.Pointer(vtbl + uintptr(index)*unsafe.Sizeof(uintptr(0))))
}

func comRelease(obj *uintptr) {
	if obj != nil && *obj != 0 {
		syscall.SyscallN(comVtbl(*obj, 2), *obj)
		*obj = 0
	}
}
