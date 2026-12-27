//go:build windows

package ipc

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"log"
	"net"
	"os/user"
	"sync"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"noduno/pkg/protocol"
	"noduno/pkg/transport"
)

var (
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	user32   = windows.NewLazySystemDLL("user32.dll")
	wtsapi32 = windows.NewLazySystemDLL("wtsapi32.dll")
	userenv  = windows.NewLazySystemDLL("userenv.dll")
	advapi32 = windows.NewLazySystemDLL("advapi32.dll")
	sasDLL   = windows.NewLazySystemDLL("sas.dll")

	procProcessIdToSessionId         = kernel32.NewProc("ProcessIdToSessionId")
	procWTSGetActiveConsoleSessionId = kernel32.NewProc("WTSGetActiveConsoleSessionId")
	procWTSEnumerateSessionsW        = wtsapi32.NewProc("WTSEnumerateSessionsW")
	procWTSQuerySessionInformationW  = wtsapi32.NewProc("WTSQuerySessionInformationW")
	procWTSQueryUserToken            = wtsapi32.NewProc("WTSQueryUserToken")
	procWTSFreeMemory                = wtsapi32.NewProc("WTSFreeMemory")
	procCreateEnvironmentBlock       = userenv.NewProc("CreateEnvironmentBlock")
	procDestroyEnvironmentBlock      = userenv.NewProc("DestroyEnvironmentBlock")
	procDuplicateTokenEx             = advapi32.NewProc("DuplicateTokenEx")
	procSetTokenInformation          = advapi32.NewProc("SetTokenInformation")
	procCreateProcessAsUserW         = advapi32.NewProc("CreateProcessAsUserW")
	procOpenInputDesktop             = user32.NewProc("OpenInputDesktop")
	procSetThreadDesktop             = user32.NewProc("SetThreadDesktop")
	procCloseDesktop                 = user32.NewProc("CloseDesktop")
	procSendSAS                      = sasDLL.NewProc("SendSAS")
)

type sessionManager struct {
	mu         sync.Mutex
	addr       string
	token      string
	conn       net.Conn
	sessionID  uint32
	username   string
	lastErr    string
	lastLaunch time.Time
	pending    map[string]chan Response
	termSinks  map[string]func(Response)
	started    bool
}

var GlobalSessionMgr = &sessionManager{
	pending:   map[string]chan Response{},
	termSinks: map[string]func(Response){},
}

func (m *sessionManager) ConnectedSessionID() uint32 {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.conn == nil {
		return 0
	}
	return m.sessionID
}

func StartSessionManager() {
	if !IsSession0() {
		return
	}
	GlobalSessionMgr.mu.Lock()
	if GlobalSessionMgr.started {
		GlobalSessionMgr.mu.Unlock()
		return
	}
	GlobalSessionMgr.started = true
	var tok [32]byte
	_, _ = rand.Read(tok[:])
	GlobalSessionMgr.token = hex.EncodeToString(tok[:])
	GlobalSessionMgr.mu.Unlock()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		GlobalSessionMgr.setErr("ipc listen failed: " + err.Error())
		return
	}
	GlobalSessionMgr.mu.Lock()
	GlobalSessionMgr.addr = ln.Addr().String()
	GlobalSessionMgr.mu.Unlock()
	log.Printf("Session 0 IPC manager listening on %s", ln.Addr().String())

	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go GlobalSessionMgr.handleHelperConn(c)
		}
	}()

	go func() {
		for {
			GlobalSessionMgr.ensureHelper()
			if GlobalSessionMgr.ConnectedSessionID() != 0 {
				time.Sleep(5 * time.Second)
			} else {
				time.Sleep(1500 * time.Millisecond)
			}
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
	var auth Request
	if err := Read(c, &auth); err != nil || auth.Op != "auth" {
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
	_ = Write(c, Response{ID: auth.ID, OK: true})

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
		m.termSinks = map[string]func(Response){}
		m.mu.Unlock()
		for id, fn := range sinks {
			fn(Response{ID: id, Kind: "term.exit", Error: "session helper disconnected", ExitCode: 1})
		}
		log.Printf("Interactive session helper disconnected (session=%d)", auth.SessionID)
		if relaunch {
			go m.ensureHelper()
		}
	}()

	for {
		var resp Response
		if err := Read(c, &resp); err != nil {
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
	sid := ActiveConsoleSessionID()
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

func AttachToInputDesktop() func() {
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

func ensureSoftwareSASPolicy() {
	k, _, err := registry.CreateKey(
		registry.LOCAL_MACHINE,
		`SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\System`,
		registry.QUERY_VALUE|registry.SET_VALUE,
	)
	if err != nil {
		return
	}
	defer k.Close()
	if v, _, err := k.GetIntegerValue("SoftwareSASGeneration"); err == nil && (v == 1 || v == 3) {
		return
	}
	_ = k.SetDWordValue("SoftwareSASGeneration", 3)
}

func SendWindowsSAS() error {
	if err := procSendSAS.Find(); err != nil {
		return fmt.Errorf("sas.dll SendSAS unavailable: %w", err)
	}
	ensureSoftwareSASPolicy()
	asUser := uintptr(0)
	if !IsSession0() {
		asUser = 1
	}
	_, _, _ = procSendSAS.Call(asUser)
	return nil
}

func CollectSessionReport() ([]protocol.UserSessionInfo, *protocol.SessionHelperStatus) {
	sessions := enumerateWTSSessions()
	if !IsSession0() {
		uname := ""
		if u, err := user.Current(); err == nil {
			uname = u.Username
		}
		return sessions, &protocol.SessionHelperStatus{
			Mode:         "interactive",
			Connected:    true,
			SessionID:    CurrentSessionID(),
			Username:     uname,
			DesktopReady: true,
		}
	}
	GlobalSessionMgr.mu.Lock()
	conn := GlobalSessionMgr.conn != nil
	sid := GlobalSessionMgr.sessionID
	uname := GlobalSessionMgr.username
	lastErr := GlobalSessionMgr.lastErr
	GlobalSessionMgr.mu.Unlock()
	return sessions, &protocol.SessionHelperStatus{
		Mode:         "session0_service",
		Connected:    conn,
		SessionID:    sid,
		Username:     uname,
		DesktopReady: conn,
		LastError:    lastErr,
	}
}
