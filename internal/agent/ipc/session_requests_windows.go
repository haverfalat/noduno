//go:build windows

package ipc

import (
	"errors"
	"time"

	"noduno/pkg/protocol"
)

func RegisterTermSink(id string, fn func(Response)) {
	GlobalSessionMgr.mu.Lock()
	GlobalSessionMgr.termSinks[id] = fn
	GlobalSessionMgr.mu.Unlock()
}

func UnregisterTermSink(id string) {
	GlobalSessionMgr.mu.Lock()
	delete(GlobalSessionMgr.termSinks, id)
	GlobalSessionMgr.mu.Unlock()
}

func Send(req Request) error {
	GlobalSessionMgr.mu.Lock()
	conn := GlobalSessionMgr.conn
	if conn == nil {
		GlobalSessionMgr.mu.Unlock()
		return errors.New("session helper not connected")
	}
	err := Write(conn, req)
	GlobalSessionMgr.mu.Unlock()
	return err
}

func Call(req Request, timeout time.Duration) (Response, error) {

	GlobalSessionMgr.mu.Lock()
	conn := GlobalSessionMgr.conn
	GlobalSessionMgr.mu.Unlock()
	if conn == nil {
		go GlobalSessionMgr.ensureHelper()
		waitDeadline := time.Now().Add(800 * time.Millisecond)
		for time.Now().Before(waitDeadline) {
			time.Sleep(40 * time.Millisecond)
			GlobalSessionMgr.mu.Lock()
			conn = GlobalSessionMgr.conn
			GlobalSessionMgr.mu.Unlock()
			if conn != nil {
				break
			}
		}
	}

	GlobalSessionMgr.mu.Lock()
	conn = GlobalSessionMgr.conn
	if conn == nil {
		GlobalSessionMgr.mu.Unlock()
		return Response{}, errors.New("interactive user session helper is not connected (no active logged-in desktop session)")
	}
	if req.ID == "" {
		req.ID = protocol.NewID()[:12]
	}
	ch := make(chan Response, 1)
	GlobalSessionMgr.pending[req.ID] = ch
	err := Write(conn, req)
	GlobalSessionMgr.mu.Unlock()
	if err != nil {
		GlobalSessionMgr.mu.Lock()
		delete(GlobalSessionMgr.pending, req.ID)
		GlobalSessionMgr.mu.Unlock()
		return Response{}, err
	}
	select {
	case resp, ok := <-ch:
		if !ok {
			return Response{}, errors.New("session helper disconnected")
		}
		if !resp.OK && resp.Error != "" {
			return resp, errors.New(resp.Error)
		}
		return resp, nil
	case <-time.After(timeout):
		GlobalSessionMgr.mu.Lock()
		delete(GlobalSessionMgr.pending, req.ID)
		GlobalSessionMgr.mu.Unlock()
		return Response{}, errors.New("session helper timed out")
	}
}
