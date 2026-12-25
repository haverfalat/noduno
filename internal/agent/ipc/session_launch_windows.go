//go:build windows

package ipc

import (
	"fmt"
	"os"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

func launchSessionHelper(sid uint32, addr, token string) error {
	var baseToken windows.Token
	desktopName := `winsta0\default`
	r, _, err := procWTSQueryUserToken.Call(uintptr(sid), uintptr(unsafe.Pointer(&baseToken)))
	if r == 0 {
		if tokErr := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_DUPLICATE|windows.TOKEN_ASSIGN_PRIMARY|windows.TOKEN_QUERY|windows.TOKEN_ADJUST_SESSIONID, &baseToken); tokErr != nil {
			return fmt.Errorf("WTSQueryUserToken(%d): %v; OpenProcessToken: %v", sid, err, tokErr)
		}
		desktopName = `winsta0\winlogon`
	}
	defer baseToken.Close()

	var primaryToken windows.Token
	const (
		tokenAllAccess = 0xF01FF
		securityImp    = 2
		tokenPrimary   = 1
		tokenSessionID = 12
	)
	r, _, err = procDuplicateTokenEx.Call(
		uintptr(baseToken),
		tokenAllAccess,
		0,
		securityImp,
		tokenPrimary,
		uintptr(unsafe.Pointer(&primaryToken)),
	)
	if r == 0 {
		return fmt.Errorf("DuplicateTokenEx: %v", err)
	}
	defer primaryToken.Close()

	if desktopName == `winsta0\winlogon` {
		sessID := sid
		r, _, err = procSetTokenInformation.Call(uintptr(primaryToken), tokenSessionID, uintptr(unsafe.Pointer(&sessID)), 4)
		if r == 0 {
			return fmt.Errorf("SetTokenInformation(TokenSessionId=%d): %v", sid, err)
		}
	}

	var envBlock uintptr
	r, _, _ = procCreateEnvironmentBlock.Call(uintptr(unsafe.Pointer(&envBlock)), uintptr(primaryToken), 0)
	if r != 0 && envBlock != 0 {
		defer procDestroyEnvironmentBlock.Call(envBlock)
	}

	envList := extractUTF16Env(envBlock)
	envList = append(envList, "NODUNO_IPC_TOKEN="+token)
	envUTF16 := encodeUTF16Env(envList)

	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmdLinePtr, err := windows.UTF16PtrFromString(fmt.Sprintf(`"%s" -session-helper -ipc-addr %s`, exe, addr))
	if err != nil {
		return err
	}
	desktopPtr, _ := windows.UTF16PtrFromString(desktopName)

	var si windows.StartupInfo
	si.Cb = uint32(unsafe.Sizeof(si))
	si.Desktop = desktopPtr
	var pi windows.ProcessInformation

	const createFlags = windows.CREATE_NO_WINDOW | windows.CREATE_UNICODE_ENVIRONMENT
	r, _, err = procCreateProcessAsUserW.Call(
		uintptr(primaryToken),
		0,
		uintptr(unsafe.Pointer(cmdLinePtr)),
		0,
		0,
		0,
		createFlags,
		uintptr(unsafe.Pointer(&envUTF16[0])),
		0,
		uintptr(unsafe.Pointer(&si)),
		uintptr(unsafe.Pointer(&pi)),
	)
	if r == 0 {
		return fmt.Errorf("CreateProcessAsUserW: %v", err)
	}
	_ = windows.CloseHandle(pi.Thread)
	_ = windows.CloseHandle(pi.Process)
	return nil
}

func extractUTF16Env(block uintptr) []string {
	if block == 0 {
		return nil
	}
	var out []string
	ptr := block
	for {
		s := windows.UTF16PtrToString((*uint16)(unsafe.Pointer(ptr)))
		if s == "" {
			break
		}
		if !strings.HasPrefix(strings.ToUpper(s), "NODUNO_IPC_TOKEN=") {
			out = append(out, s)
		}
		ptr += uintptr(len(syscall.StringToUTF16(s))) * 2
	}
	return out
}

func encodeUTF16Env(vars []string) []uint16 {
	var buf []uint16
	for _, v := range vars {
		buf = append(buf, syscall.StringToUTF16(v)...)
	}
	buf = append(buf, 0)
	return buf
}
