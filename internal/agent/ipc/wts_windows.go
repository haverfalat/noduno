//go:build windows

package ipc

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"

	"noduno/pkg/protocol"
)

type wtsSessionInfo struct {
	SessionID      uint32
	WinStationName *uint16
	State          uint32
}

const (
	wtsUserName   = 5
	wtsDomainName = 7
)

func CurrentSessionID() uint32 {
	var sid uint32
	_, _, _ = procProcessIdToSessionId.Call(uintptr(windows.GetCurrentProcessId()), uintptr(unsafe.Pointer(&sid)))
	return sid
}

func IsSession0() bool {
	return CurrentSessionID() == 0
}

func DesktopAccessError() error {
	if IsSession0() && GlobalSessionMgr.ConnectedSessionID() == 0 {
		return fmt.Errorf("No active interactive Windows user session helper connected (waiting for user sign-in)")
	}
	return nil
}

func ActiveConsoleSessionID() uint32 {
	r, _, _ := procWTSGetActiveConsoleSessionId.Call()
	return uint32(r)
}

func wtsQueryString(sid uint32, infoClass uint32) string {
	var buf *uint16
	var bytes uint32
	r, _, _ := procWTSQuerySessionInformationW.Call(0, uintptr(sid), uintptr(infoClass), uintptr(unsafe.Pointer(&buf)), uintptr(unsafe.Pointer(&bytes)))
	if r == 0 || buf == nil {
		return ""
	}
	defer procWTSFreeMemory.Call(uintptr(unsafe.Pointer(buf)))
	return windows.UTF16PtrToString(buf)
}

func wtsStateName(st uint32) string {
	switch st {
	case 0:
		return "active"
	case 1:
		return "connected"
	case 4:
		return "disconnected"
	case 5:
		return "idle"
	case 6:
		return "listen"
	default:
		return "other"
	}
}

func enumerateWTSSessions() []protocol.UserSessionInfo {
	var pInfo uintptr
	var count uint32
	r, _, _ := procWTSEnumerateSessionsW.Call(0, 0, 1, uintptr(unsafe.Pointer(&pInfo)), uintptr(unsafe.Pointer(&count)))
	if r == 0 || pInfo == 0 {
		return nil
	}
	defer procWTSFreeMemory.Call(pInfo)

	activeID := ActiveConsoleSessionID()
	helperSID := GlobalSessionMgr.ConnectedSessionID()
	stride := unsafe.Sizeof(wtsSessionInfo{})
	var out []protocol.UserSessionInfo
	for i := uint32(0); i < count; i++ {
		item := (*wtsSessionInfo)(unsafe.Pointer(pInfo + uintptr(i)*stride))
		if item.SessionID == 0 {
			continue
		}
		uname := wtsQueryString(item.SessionID, wtsUserName)
		state := wtsStateName(item.State)
		if uname == "" {
			if item.SessionID != activeID {
				continue
			}
			uname = "(Login Screen)"
			state = "login_screen"
		}
		domain := wtsQueryString(item.SessionID, wtsDomainName)
		station := ""
		if item.WinStationName != nil {
			station = windows.UTF16PtrToString(item.WinStationName)
		}
		out = append(out, protocol.UserSessionInfo{
			SessionID:       item.SessionID,
			Username:        uname,
			Domain:          domain,
			Station:         station,
			State:           state,
			Active:          item.SessionID == activeID && item.State == 0,
			HelperConnected: helperSID != 0 && item.SessionID == helperSID,
		})
	}
	return out
}
