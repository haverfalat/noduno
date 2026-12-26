//go:build windows

package files

import (
	"strings"
	"syscall"
	"unsafe"
)

var (
	filesKernel32  = syscall.NewLazyDLL("kernel32.dll")
	pFilesVolInfoW = filesKernel32.NewProc("GetVolumeInformationW")
)

func VolumeLabel(root string) string {
	ptr, err := syscall.UTF16PtrFromString(root)
	if err != nil {
		return ""
	}
	var buf [261]uint16
	r, _, _ := pFilesVolInfoW.Call(
		uintptr(unsafe.Pointer(ptr)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
		0, 0, 0, 0, 0,
	)
	if r == 0 {
		return ""
	}
	return strings.TrimSpace(syscall.UTF16ToString(buf[:]))
}
