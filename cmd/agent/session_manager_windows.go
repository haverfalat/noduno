//go:build windows

package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/user"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"noduno/internal/protocol"
	"noduno/internal/transport"
)

var (
	wtsapi32 = windows.NewLazySystemDLL("wtsapi32.dll")
	userenv  = windows.NewLazySystemDLL("userenv.dll")
	advapi32 = windows.NewLazySystemDLL("advapi32.dll")
	sasDLL   = windows.NewLazySystemDLL("sas.dll")

	procProcessIdToSessionId          = kernel32.NewProc("ProcessIdToSessionId")
	procWTSGetActiveConsoleSessionId  = kernel32.NewProc("WTSGetActiveConsoleSessionId")
	procWTSEnumerateSessionsW         = wtsapi32.NewProc("WTSEnumerateSessionsW")
	procWTSQuerySessionInformationW   = wtsapi32.NewProc("WTSQuerySessionInformationW")
	procWTSQueryUserToken             = wtsapi32.NewProc("WTSQueryUserToken")
	procWTSFreeMemory                 = wtsapi32.NewProc("WTSFreeMemory")
	procCreateEnvironmentBlock        = userenv.NewProc("CreateEnvironmentBlock")
	procDestroyEnvironmentBlock       = userenv.NewProc("DestroyEnvironmentBlock")
	procDuplicateTokenEx              = advapi32.NewProc("DuplicateTokenEx")
	procSetTokenInformation           = advapi32.NewProc("SetTokenInformation")
	procCreateProcessAsUserW          = advapi32.NewProc("CreateProcessAsUserW")
	procOpenInputDesktop              = user32.NewProc("OpenInputDesktop")
	procSetThreadDesktop              = user32.NewProc("SetThreadDesktop")
	procCloseDesktop                  = user32.NewProc("CloseDesktop")
	procSendSAS                       = sasDLL.NewProc("SendSAS")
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

func currentSessionID() uint32 {
	var sid uint32
	_, _, _ = procProcessIdToSessionId.Call(uintptr(windows.GetCurrentProcessId()), uintptr(unsafe.Pointer(&sid)))
	return sid
}

func isSession0() bool {
	return currentSessionID() == 0
}

func activeConsoleSessionID() uint32 {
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

	activeID := activeConsoleSessionID()
	helperSID := globalSessionMgr.connectedSessionID()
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

type sessionManager struct {
	mu         sync.Mutex
	addr       string
	token      string
	conn       net.Conn
	sessionID  uint32
	username   string
	lastErr    string
	lastLaunch time.Time
	pending    map[string]chan ipcResponse
	termSinks  map[string]func(ipcResponse)
	started    bool
}

var globalSessionMgr = &sessionManager{
	pending:   map[string]chan ipcResponse{},
	termSinks: map[string]func(ipcResponse){},
}

func (m *sessionManager) connectedSessionID() uint32 {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.conn == nil {
		return 0
	}
	return m.sessionID
}

func startSessionManager() {
	if !isSession0() {
		return
	}
	globalSessionMgr.mu.Lock()
	if globalSessionMgr.started {
		globalSessionMgr.mu.Unlock()
		return
	}
	globalSessionMgr.started = true
	var tok [32]byte
	_, _ = rand.Read(tok[:])
	globalSessionMgr.token = hex.EncodeToString(tok[:])
	globalSessionMgr.mu.Unlock()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		globalSessionMgr.setErr("ipc listen failed: " + err.Error())
		return
	}
	globalSessionMgr.mu.Lock()
	globalSessionMgr.addr = ln.Addr().String()
	globalSessionMgr.mu.Unlock()
	log.Printf("Session 0 IPC manager listening on %s", ln.Addr().String())

	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go globalSessionMgr.handleHelperConn(c)
		}
	}()

	// Monitor active console session and keep an interactive helper running in it.
	go func() {
		for {
			globalSessionMgr.ensureHelper()
			time.Sleep(1500 * time.Millisecond)
		}
	}()
}

func (m *sessionManager) setErr(s string) {
	m.mu.Lock()
	m.lastErr = s
	m.mu.Unlock()
}

func (m *sessionManager) handleHelperConn(c net.Conn) {
	transport.ConfigureDirectTCP(c)
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	var auth ipcRequest
	if err := readIPC(c, &auth); err != nil || auth.Op != "auth" {
		_ = c.Close()
		return
	}
	m.mu.Lock()
	ok := subtle.ConstantTimeCompare([]byte(auth.Token), []byte(m.token)) == 1
	m.mu.Unlock()
	if !ok {
		_ = c.Close()
		return
	}
	_ = c.SetReadDeadline(time.Time{})
	_ = writeIPC(c, ipcResponse{ID: auth.ID, OK: true})

	m.mu.Lock()
	if m.conn != nil {
		_ = m.conn.Close()
	}
	m.conn = c
	m.sessionID = auth.SessionID
	m.username = auth.Username
	m.lastErr = ""
	m.lastLaunch = time.Time{}
	m.mu.Unlock()
	log.Printf("Interactive session helper connected (session=%d user=%s)", auth.SessionID, auth.Username)

	defer func() {
		_ = c.Close()
		relaunch := false
		m.mu.Lock()
		if m.conn == c {
			m.conn = nil
			m.sessionID = 0
			m.username = ""
			m.lastLaunch = time.Time{}
			relaunch = true
		}
		for id, ch := range m.pending {
			close(ch)
			delete(m.pending, id)
		}
		sinks := m.termSinks
		m.termSinks = map[string]func(ipcResponse){}
		m.mu.Unlock()
		for id, fn := range sinks {
			fn(ipcResponse{ID: id, Kind: "term.exit", Error: "session helper disconnected", ExitCode: 1})
		}
		log.Printf("Interactive session helper disconnected (session=%d)", auth.SessionID)
		if relaunch {
			go m.ensureHelper()
		}
	}()

	for {
		var resp ipcResponse
		if err := readIPC(c, &resp); err != nil {
			return
		}
		if resp.Kind == "term.output" || resp.Kind == "term.exit" {
			m.mu.Lock()
			sink := m.termSinks[resp.ID]
			if resp.Kind == "term.exit" {
				delete(m.termSinks, resp.ID)
			}
			m.mu.Unlock()
			if sink != nil {
				sink(resp)
			}
			continue
		}
		m.mu.Lock()
		ch := m.pending[resp.ID]
		delete(m.pending, resp.ID)
		m.mu.Unlock()
		if ch != nil {
			ch <- resp
		}
	}
}

func (m *sessionManager) ensureHelper() {
	sid := activeConsoleSessionID()
	if sid == 0 || sid == 0xFFFFFFFF {
		return
	}
	m.mu.Lock()
	already := m.conn != nil && m.sessionID == sid
	spawning := !m.lastLaunch.IsZero() && time.Since(m.lastLaunch) < 4*time.Second
	addr := m.addr
	tok := m.token
	if !already && !spawning && addr != "" {
		m.lastLaunch = time.Now()
	}
	m.mu.Unlock()
	if already || spawning || addr == "" {
		return
	}
	if err := launchSessionHelper(sid, addr, tok); err != nil {
		m.mu.Lock()
		m.lastLaunch = time.Time{}
		m.lastErr = err.Error()
		m.mu.Unlock()
		log.Printf("launchSessionHelper(session=%d): %v", sid, err)
	}
}

// attachToInputDesktop switches the calling thread onto the currently active
// input desktop (Default, Winlogon lock/login screen, or UAC secure desktop).
func attachToInputDesktop() func() {
	const desktopAllAccess = 0x01FF
	hDesk, _, _ := procOpenInputDesktop.Call(0, 0, desktopAllAccess)
	if hDesk == 0 {
		return func() {}
	}
	r, _, _ := procSetThreadDesktop.Call(hDesk)
	if r == 0 {
		_, _, _ = procCloseDesktop.Call(hDesk)
		return func() {}
	}
	return func() {
		_, _, _ = procCloseDesktop.Call(hDesk)
	}
}

// sendWindowsSAS dispatches a Software Secure Attention Sequence (Ctrl+Alt+Del).
// Requires running as a Windows service (LocalSystem) or having SoftwareSASGeneration enabled.
func sendWindowsSAS() error {
	if err := procSendSAS.Find(); err != nil {
		return fmt.Errorf("sas.dll SendSAS unavailable: %w", err)
	}
	_, _, _ = procSendSAS.Call(0)
	return nil
}

func launchSessionHelper(sid uint32, addr, token string) error {
	var baseToken windows.Token
	desktopName := `winsta0\default`
	r, _, err := procWTSQueryUserToken.Call(uintptr(sid), uintptr(unsafe.Pointer(&baseToken)))
	if r == 0 {
		// No logged-in user (login screen / Winlogon): duplicate our SYSTEM token
		// and re-target it to the active console session.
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

	// Build a UTF-16 environment block containing the user's env + NODUNO_IPC_TOKEN.
	envList := extractUTF16Env(envBlock)
	envList = append(envList, "NODUNO_IPC_TOKEN="+token)
	envUTF16 := encodeUTF16Env(envList)

	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmdLine := fmt.Sprintf(`"%s" -session-helper -ipc-addr %s`, exe, addr)
	cmdLinePtr, err := windows.UTF16PtrFromString(cmdLine)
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
		u := syscall.StringToUTF16(v)
		buf = append(buf, u...)
	}
	buf = append(buf, 0)
	return buf
}

func registerTermSink(id string, fn func(ipcResponse)) {
	globalSessionMgr.mu.Lock()
	globalSessionMgr.termSinks[id] = fn
	globalSessionMgr.mu.Unlock()
}

func unregisterTermSink(id string) {
	globalSessionMgr.mu.Lock()
	delete(globalSessionMgr.termSinks, id)
	globalSessionMgr.mu.Unlock()
}

func sessionHelperSend(req ipcRequest) error {
	globalSessionMgr.mu.Lock()
	conn := globalSessionMgr.conn
	if conn == nil {
		globalSessionMgr.mu.Unlock()
		return errors.New("session helper not connected")
	}
	err := writeIPC(conn, req)
	globalSessionMgr.mu.Unlock()
	return err
}

func sessionHelperCall(req ipcRequest, timeout time.Duration) (ipcResponse, error) {
	// If the helper is momentarily reconnecting/spawning, trigger ensureHelper and wait up to 800ms.
	globalSessionMgr.mu.Lock()
	conn := globalSessionMgr.conn
	globalSessionMgr.mu.Unlock()
	if conn == nil {
		go globalSessionMgr.ensureHelper()
		waitDeadline := time.Now().Add(800 * time.Millisecond)
		for time.Now().Before(waitDeadline) {
			time.Sleep(40 * time.Millisecond)
			globalSessionMgr.mu.Lock()
			conn = globalSessionMgr.conn
			globalSessionMgr.mu.Unlock()
			if conn != nil {
				break
			}
		}
	}

	globalSessionMgr.mu.Lock()
	conn = globalSessionMgr.conn
	if conn == nil {
		globalSessionMgr.mu.Unlock()
		return ipcResponse{}, errors.New("interactive user session helper is not connected (no active logged-in desktop session)")
	}
	if req.ID == "" {
		req.ID = protocol.NewID()[:12]
	}
	ch := make(chan ipcResponse, 1)
	globalSessionMgr.pending[req.ID] = ch
	err := writeIPC(conn, req)
	globalSessionMgr.mu.Unlock()
	if err != nil {
		globalSessionMgr.mu.Lock()
		delete(globalSessionMgr.pending, req.ID)
		globalSessionMgr.mu.Unlock()
		return ipcResponse{}, err
	}
	select {
	case resp, ok := <-ch:
		if !ok {
			return ipcResponse{}, errors.New("session helper disconnected")
		}
		if !resp.OK && resp.Error != "" {
			return resp, errors.New(resp.Error)
		}
		return resp, nil
	case <-time.After(timeout):
		globalSessionMgr.mu.Lock()
		delete(globalSessionMgr.pending, req.ID)
		globalSessionMgr.mu.Unlock()
		return ipcResponse{}, errors.New("session helper timed out")
	}
}

func collectSessionReport() ([]protocol.UserSessionInfo, *protocol.SessionHelperStatus) {
	sessions := enumerateWTSSessions()
	if !isSession0() {
		uname := ""
		if u, err := user.Current(); err == nil {
			uname = u.Username
		}
		return sessions, &protocol.SessionHelperStatus{
			Mode:         "interactive",
			Connected:    true,
			SessionID:    currentSessionID(),
			Username:     uname,
			DesktopReady: true,
		}
	}
	globalSessionMgr.mu.Lock()
	conn := globalSessionMgr.conn != nil
	sid := globalSessionMgr.sessionID
	uname := globalSessionMgr.username
	lastErr := globalSessionMgr.lastErr
	globalSessionMgr.mu.Unlock()
	return sessions, &protocol.SessionHelperStatus{
		Mode:         "session0_service",
		Connected:    conn,
		SessionID:    sid,
		Username:     uname,
		DesktopReady: conn,
		LastError:    lastErr,
	}
}
