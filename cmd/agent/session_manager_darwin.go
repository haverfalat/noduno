//go:build darwin

package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"log"
	"net"
	"os"
	"os/user"
	"strconv"
	"sync"
	"syscall"
	"time"

	"noduno/internal/protocol"
)

const (
	darwinIPCSocketPath = "/var/run/noduno-session.sock"
	darwinIPCTokenPath  = "/var/run/noduno-session.token"
)

type darwinSessionMgr struct {
	mu        sync.Mutex
	started   bool
	token     string
	conn      net.Conn
	uid       uint32
	username  string
	pending   map[string]chan ipcResponse
	lastErr   string
	listener  net.Listener
}

var globalDarwinMgr = &darwinSessionMgr{
	pending: map[string]chan ipcResponse{},
}

func startSessionManager() {
	if os.Geteuid() != 0 {
		return
	}
	globalDarwinMgr.mu.Lock()
	if globalDarwinMgr.started {
		globalDarwinMgr.mu.Unlock()
		return
	}
	globalDarwinMgr.started = true
	var tok [32]byte
	_, _ = rand.Read(tok[:])
	globalDarwinMgr.token = hex.EncodeToString(tok[:])
	globalDarwinMgr.mu.Unlock()

	_ = os.Remove(darwinIPCSocketPath)
	ln, err := net.Listen("unix", darwinIPCSocketPath)
	if err != nil {
		globalDarwinMgr.mu.Lock()
		globalDarwinMgr.lastErr = "ipc listen failed: " + err.Error()
		globalDarwinMgr.mu.Unlock()
		return
	}
	_ = os.Chmod(darwinIPCSocketPath, 0o666)
	_ = os.WriteFile(darwinIPCTokenPath, []byte(globalDarwinMgr.token), 0o644)

	globalDarwinMgr.mu.Lock()
	globalDarwinMgr.listener = ln
	globalDarwinMgr.mu.Unlock()
	log.Printf("macOS root daemon IPC listening on %s", darwinIPCSocketPath)

	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go globalDarwinMgr.handleHelperConn(c)
		}
	}()
}

func (m *darwinSessionMgr) handleHelperConn(c net.Conn) {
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
	m.uid = auth.SessionID
	m.username = auth.Username
	m.lastErr = ""
	m.mu.Unlock()
	log.Printf("macOS GUI session helper connected (uid=%d user=%s)", auth.SessionID, auth.Username)

	defer func() {
		_ = c.Close()
		m.mu.Lock()
		if m.conn == c {
			m.conn = nil
			m.uid = 0
			m.username = ""
		}
		for id, ch := range m.pending {
			close(ch)
			delete(m.pending, id)
		}
		m.mu.Unlock()
		log.Printf("macOS GUI session helper disconnected (uid=%d)", auth.SessionID)
	}()

	for {
		var resp ipcResponse
		if err := readIPC(c, &resp); err != nil {
			return
		}
		m.mu.Lock()
		ch := m.pending[resp.ID]
		if ch != nil {
			delete(m.pending, resp.ID)
		}
		m.mu.Unlock()
		if ch != nil {
			ch <- resp
		}
	}
}

func darwinSessionHelperCall(req ipcRequest, timeout time.Duration) (ipcResponse, error) {
	globalDarwinMgr.mu.Lock()
	conn := globalDarwinMgr.conn
	if conn == nil {
		globalDarwinMgr.mu.Unlock()
		return ipcResponse{}, errors.New("macOS GUI session helper not connected")
	}
	if req.ID == "" {
		req.ID = protocol.NewID()
	}
	ch := make(chan ipcResponse, 1)
	globalDarwinMgr.pending[req.ID] = ch
	err := writeIPC(conn, req)
	if err != nil {
		delete(globalDarwinMgr.pending, req.ID)
		globalDarwinMgr.mu.Unlock()
		return ipcResponse{}, err
	}
	globalDarwinMgr.mu.Unlock()

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case resp, ok := <-ch:
		if !ok {
			return ipcResponse{}, errors.New("macOS GUI session helper disconnected")
		}
		return resp, nil
	case <-timer.C:
		globalDarwinMgr.mu.Lock()
		delete(globalDarwinMgr.pending, req.ID)
		globalDarwinMgr.mu.Unlock()
		return ipcResponse{}, errors.New("macOS GUI session helper timeout")
	}
}

func collectSessionReport() ([]protocol.UserSessionInfo, *protocol.SessionHelperStatus) {
	consoleUser := ""
	consoleUID := uint32(0)
	state := "active"
	if fi, err := os.Stat("/dev/console"); err == nil {
		if st, ok := fi.Sys().(*syscall.Stat_t); ok {
			consoleUID = st.Uid
			if u, err := user.LookupId(strconv.FormatUint(uint64(st.Uid), 10)); err == nil {
				consoleUser = u.Username
			}
		}
	}
	if consoleUser == "" || consoleUser == "root" {
		state = "login_screen"
		if consoleUser == "" {
			consoleUser = "(Login Window)"
		}
	}
	mode := "user_agent"
	desktopReady := os.Geteuid() != 0
	lastErr := ""
	if os.Geteuid() == 0 {
		mode = "system_daemon"
		globalDarwinMgr.mu.Lock()
		desktopReady = globalDarwinMgr.conn != nil
		lastErr = globalDarwinMgr.lastErr
		globalDarwinMgr.mu.Unlock()
	}
	return []protocol.UserSessionInfo{{
			SessionID:       consoleUID,
			Username:        consoleUser,
			State:           state,
			Active:          true,
			HelperConnected: desktopReady,
		}}, &protocol.SessionHelperStatus{
			Mode:         mode,
			Connected:    desktopReady,
			Username:     consoleUser,
			DesktopReady: desktopReady,
			LastError:    lastErr,
		}
}
