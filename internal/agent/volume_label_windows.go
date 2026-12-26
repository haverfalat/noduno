//go:build windows

package agent

import (
	"strings"
	"syscall"
	"unsafe"
)

var (
	volKernel32  = syscall.NewLazyDLL("kernel32.dll")
	pGetVolInfoW = volKernel32.NewProc("GetVolumeInformationW")
)

func volumeLabel(mount string) string {
	m := strings.TrimSpace(mount)
	if m == "" {
		return ""
	}
	if !strings.HasSuffix(m, `\`) {
		m += `\`
	}
	rootPtr, err := syscall.UTF16PtrFromString(m)
	if err != nil {
		return ""
	}
	var buf [261]uint16
	r, _, _ := pGetVolInfoW.Call(
		uintptr(unsafe.Pointer(rootPtr)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
		0, 0, 0, 0, 0,
	)
	if r == 0 {
		return ""
	}
	return strings.TrimSpace(syscall.UTF16ToString(buf[:]))
}
